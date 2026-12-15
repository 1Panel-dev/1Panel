package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/utils/controller"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/docker/docker/client"
)

// Serialize daemon.json read-modify-write operations through verification and rollback.
var dockerConfigMu sync.Mutex

func dockerDebugState(cli *client.Client) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	info, err := cli.Info(ctx)
	return info.Debug, err
}

func dockerDaemonService() string {
	if constant.DaemonJsonPath == "/var/snap/docker/current/config/daemon.json" {
		return "snap.docker.dockerd"
	}
	return "docker"
}

func updateDockerDebug(value string) error {
	if value != "enable" && value != "disable" {
		return fmt.Errorf("unsupported Docker debug setting %q", value)
	}
	cli, err := docker.NewDockerClient()
	if err != nil {
		return err
	}
	defer cli.Close()
	if cli.DaemonHost() != "unix:///var/run/docker.sock" {
		return fmt.Errorf("Docker debug requires the default local Docker socket")
	}
	dockerConfigMu.Lock()
	defer dockerConfigMu.Unlock()
	before, err := dockerDebugState(cli)
	if err != nil {
		return fmt.Errorf("read Docker debug status: %w", err)
	}
	return applyDockerDebug(value == "enable", before, func(want bool) error {
		return reloadDockerDebug(cli, want)
	})
}

func reloadDockerDebug(cli *client.Client, want bool) error {
	if err := controller.Handle("reload", dockerDaemonService()); err != nil {
		return fmt.Errorf("reload Docker: %w", err)
	}
	// The service manager may return before dockerd processes SIGHUP.
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := dockerDebugState(cli)
		if err == nil && got == want {
			return nil
		}
		if time.Now().After(deadline) {
			if err != nil {
				return fmt.Errorf("verify Docker debug status: %w", err)
			}
			return fmt.Errorf("Docker debug mode did not change to %t", want)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func applyDockerDebug(enabled, running bool, reload func(bool) error) error {
	target := constant.DaemonJsonPath
	original, err := os.ReadFile(target)
	existed := err == nil
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	config := make(map[string]json.RawMessage)
	if existed {
		if err := json.Unmarshal(original, &config); err != nil {
			return fmt.Errorf("parse Docker configuration: %w", err)
		}
		if config == nil {
			return fmt.Errorf("Docker configuration must be a JSON object")
		}
	}
	var configured bool
	if raw, ok := config["debug"]; ok {
		if string(raw) == "null" || json.Unmarshal(raw, &configured) != nil {
			return fmt.Errorf("Docker debug must be a boolean")
		}
	}
	if enabled {
		if raw, ok := config["log-level"]; ok && string(raw) != `"info"` && string(raw) != `"debug"` {
			return fmt.Errorf("Docker debug requires log-level info or debug")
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
	current, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(current, updated) {
		return fmt.Errorf("%w; cannot safely restore changed Docker configuration", cause)
	}
	// Restore the live value explicitly. The original file may omit debug or
	// contain a pending change that must not be applied during recovery.
	config["debug"] = json.RawMessage(strconv.FormatBool(running))
	recovery, err := json.MarshalIndent(config, "", "\t")
	if err != nil {
		return fmt.Errorf("%w; prepare Docker recovery: %v", cause, err)
	}
	if err := writeDockerDaemonConfig(recovery, false); err != nil {
		return fmt.Errorf("%w; restore Docker configuration: %v", cause, err)
	}
	reloadErr := reload(running)
	current, err = os.ReadFile(target)
	if err != nil || !bytes.Equal(current, recovery) {
		return fmt.Errorf("%w; configuration changed during Docker recovery", cause)
	}
	if existed {
		err = writeDockerDaemonConfig(original, false)
	} else {
		err = os.Remove(target)
	}
	if err != nil {
		return fmt.Errorf("%w; restore original Docker configuration: %v", cause, err)
	}
	if reloadErr != nil {
		return fmt.Errorf("%w; configuration restored but runtime recovery unconfirmed: %v", cause, reloadErr)
	}
	return fmt.Errorf("%w; previous configuration restored", cause)
}
