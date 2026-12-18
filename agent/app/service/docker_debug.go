package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/utils/controller"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
)

// Serialize daemon.json read-modify-write operations through verification and rollback.
var dockerConfigMu sync.Mutex

func dockerDaemonService() string {
	if constant.DaemonJsonPath == "/var/snap/docker/current/config/daemon.json" {
		return "snap.docker.dockerd"
	}
	return "docker"
}

func updateDockerDebug(value string) error {
	if value != "enable" && value != "disable" {
		return buserr.New("ErrInvalidParams")
	}
	cli, err := docker.NewDockerClient()
	if err != nil {
		return err
	}
	defer cli.Close()
	if cli.DaemonHost() != "unix:///var/run/docker.sock" {
		return buserr.New("ErrDockerDebugLocal")
	}
	dockerConfigMu.Lock()
	defer dockerConfigMu.Unlock()
	read := func(ctx context.Context) (bool, error) {
		info, err := cli.Info(ctx)
		return info.Debug, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	before, err := read(ctx)
	cancel()
	if err != nil {
		return buserr.New("ErrDockerFailed")
	}
	reload := func(want bool) error {
		if err := controller.Handle("reload", dockerDaemonService()); err != nil {
			return err
		}
		return verifyDockerDebug(read, want, 5*time.Second)
	}
	return applyDockerDebug(value == "enable", before, reload, func() error {
		return verifyDockerDebug(read, before, 2*time.Second)
	})
}

// SIGHUP is asynchronous. Require a stable state even when the first sample
// already matches the rollback target.
func verifyDockerDebug(read func(context.Context) (bool, error), want bool, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	var since time.Time
	for {
		got, err := read(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || got != want {
			since = time.Time{}
		} else if since.IsZero() {
			since = time.Now()
		} else if time.Since(since) >= time.Second {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.Join(ctx.Err(), err)
		case <-ticker.C:
		}
	}
}

func applyDockerDebug(enabled, running bool, reload func(bool) error, verifyRestored func() error) error {
	target := constant.DaemonJsonPath
	original, err := os.ReadFile(target)
	existed := err == nil
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	config := make(map[string]json.RawMessage)
	if existed && (json.Unmarshal(original, &config) != nil || config == nil) {
		return buserr.New("ErrConfigParse")
	}
	var configured bool
	if raw, ok := config["debug"]; ok {
		if string(raw) == "null" || json.Unmarshal(raw, &configured) != nil {
			return buserr.New("ErrConfigParse")
		}
	}
	if raw, ok := config["log-level"]; enabled && ok {
		var level *string
		if json.Unmarshal(raw, &level) != nil || level == nil {
			return buserr.New("ErrDockerDebugLevel")
		}
		switch strings.ToLower(*level) {
		case "", "info", "debug":
		default:
			return buserr.New("ErrDockerDebugLevel")
		}
	}
	if configured == enabled && running == enabled {
		return nil
	}
	config["debug"] = json.RawMessage(strconv.FormatBool(enabled))
	updated, err := json.MarshalIndent(config, "", "\t")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	if err := writeDockerDaemonConfig(updated, true); err != nil {
		return err
	}
	if running == enabled {
		return nil
	}
	cause := reload(enabled)
	if cause == nil {
		return nil
	}
	unconfirmed := func(detail error) error {
		failure := errors.Join(cause, detail)
		return buserr.WithDetail("ErrDockerDebugRecovery", failure, failure)
	}
	checkFile := func(expected []byte) error {
		current, err := os.ReadFile(target)
		if err != nil {
			return err
		}
		if !bytes.Equal(current, expected) {
			return errors.New("daemon.json changed during rollback")
		}
		return nil
	}
	if err := checkFile(updated); err != nil {
		return unconfirmed(err)
	}
	// Restore the live value explicitly. The original file may omit debug or
	// contain a pending change that must not be applied during recovery.
	config["debug"] = json.RawMessage(strconv.FormatBool(running))
	recovery, err := json.MarshalIndent(config, "", "\t")
	if err != nil {
		return unconfirmed(err)
	}
	if err := writeDockerDaemonConfig(recovery, false); err != nil {
		return unconfirmed(err)
	}
	reloadErr := reload(running)
	if err := checkFile(recovery); err != nil {
		return unconfirmed(errors.Join(reloadErr, err))
	}
	if existed {
		err = writeDockerDaemonConfig(original, false)
	} else {
		err = os.Remove(target)
	}
	if err != nil || reloadErr != nil {
		return unconfirmed(errors.Join(reloadErr, err))
	}
	// The original file may omit debug. Check the runtime again without reloading it.
	if err := verifyRestored(); err != nil {
		return unconfirmed(err)
	}
	return buserr.WithDetail("ErrDockerDebugRestored", cause, cause)
}
