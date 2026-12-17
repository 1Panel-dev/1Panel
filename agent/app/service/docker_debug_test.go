package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/docker/docker/api/types/swarm"
)

func debugTestPath(t *testing.T) string {
	t.Helper()
	old := constant.DaemonJsonPath
	t.Cleanup(func() { constant.DaemonJsonPath = old })
	constant.DaemonJsonPath = filepath.Join(t.TempDir(), "daemon.json")
	return constant.DaemonJsonPath
}

func TestDockerDebugToggle(t *testing.T) {
	path := debugTestPath(t)
	if err := os.WriteFile(path, []byte(`{"live-restore":true,"registry-mirrors":["https://example.org"],"log-level":"info"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		called := false
		err := applyDockerDebug(want, !want, func(enabled bool) error {
			called = true
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var conf struct {
				Debug   bool
				Live    bool     `json:"live-restore"`
				Mirrors []string `json:"registry-mirrors"`
			}
			if json.Unmarshal(data, &conf) != nil || enabled != want || conf.Debug != want || !conf.Live || len(conf.Mirrors) != 1 || conf.Mirrors[0] != "https://example.org" {
				t.Fatalf("unexpected configuration: %s", data)
			}
			return nil
		}, nil)
		if err != nil || !called {
			t.Fatalf("reload=%v, err=%v", called, err)
		}
	}
}

func TestDockerDebugRejectInvalid(t *testing.T) {
	path := debugTestPath(t)
	for _, input := range []string{"{", "null", `{"debug":"false"}`, `{"log-level":"warn"}`, `{"log-level":null}`, `{"log-level":1}`} {
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		err := applyDockerDebug(true, false, func(bool) error { t.Fatal("unexpected reload"); return nil }, nil)
		got, readErr := os.ReadFile(path)
		if err == nil || readErr != nil || string(got) != input {
			t.Fatalf("invalid input modified: %q, %v", got, err)
		}
	}
}

func TestDockerDebugRollback(t *testing.T) {
	path := debugTestPath(t)
	for _, original := range []string{"", `{ "debug": false }`, `{"debug":true}`, `{"live-restore":true}`} {
		if original != "" {
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
		}
		failed := errors.New("reload failed")
		calls := 0
		verified := false
		err := applyDockerDebug(true, false, func(enabled bool) error {
			calls++
			data, err := os.ReadFile(path)
			var config struct {
				Debug *bool `json:"debug"`
			}
			if err != nil || json.Unmarshal(data, &config) != nil || config.Debug == nil || *config.Debug != enabled {
				t.Fatalf("expected explicit debug=%t at reload, got %s (%v)", enabled, data, err)
			}
			if enabled {
				return failed
			}
			return nil
		}, func() error {
			verified = true
			got, readErr := os.ReadFile(path)
			if string(got) != original || os.IsNotExist(readErr) != (original == "") {
				t.Fatal("runtime checked before original file was restored")
			}
			return nil
		})
		failure, ok := err.(buserr.BusinessError)
		if !ok || failure.Msg != "ErrDockerDebugRestored" || !errors.Is(failure.Err, failed) {
			t.Fatal("expected confirmed rollback with the original reload error")
		}
		if calls != 2 || !verified {
			t.Fatalf("reloads=%d verified=%v", calls, verified)
		}
	}
}

func TestDockerRestartValidation(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "daemon.json")
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "dockerd"), []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := validateDockerRestartConfig(file); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("restart created daemon.json")
	}
	if err := os.WriteFile(file, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if validateDockerRestartConfig(file) == nil {
		t.Fatal("existing configuration bypassed validation")
	}
}

func TestDockerSwarmStatus(t *testing.T) {
	for _, tc := range []struct {
		state           swarm.LocalNodeState
		active, unknown bool
	}{
		{"", false, true}, {"pending", false, true}, {"error", false, true}, {"locked", false, true},
		{"active", true, false}, {"inactive", false, false},
	} {
		active, unknown := dockerSwarmStatus(tc.state)
		if active != tc.active || unknown != tc.unknown {
			t.Fatalf("state=%q active=%t unknown=%t", tc.state, active, unknown)
		}
	}
}

func TestDockerDebugDelayedReload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		start := time.Now()
		err := verifyDockerDebug(func(context.Context) (bool, error) {
			calls++
			switch calls {
			case 2:
				return true, nil // first reload arrived during recovery
			case 3:
				return false, context.DeadlineExceeded
			default:
				return false, nil
			}
		}, false, 2*time.Second)
		if err != nil || time.Since(start) < 1600*time.Millisecond {
			t.Fatalf("unstable result after %v: %v", time.Since(start), err)
		}
	})
}

func TestDockerDebugVerificationDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		err := verifyDockerDebug(func(ctx context.Context) (bool, error) {
			calls++
			if calls == 2 {
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("missing Docker Info deadline")
				}
				<-ctx.Done()
			}
			return true, nil
		}, true, 2*time.Second)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("accepted a late match: %v", err)
		}
	})
}

func TestDockerDebugConcurrentChange(t *testing.T) {
	path := debugTestPath(t)
	changed := []byte(`{"debug":true,"live-restore":true}`)
	for _, duringRecovery := range []bool{false, true} {
		err := applyDockerDebug(true, false, func(want bool) error {
			if want != duringRecovery {
				if err := os.WriteFile(path, changed, 0600); err != nil {
					t.Fatal(err)
				}
			}
			return errors.New("reload failed")
		}, nil)
		failure, ok := err.(buserr.BusinessError)
		got, readErr := os.ReadFile(path)
		if !ok || failure.Msg != "ErrDockerDebugRecovery" || readErr != nil || string(got) != string(changed) {
			t.Fatalf("external change lost: %s, %v", got, err)
		}
	}
}

func TestDockerDebugPreserveLogLevel(t *testing.T) {
	path := debugTestPath(t)
	for _, level := range []string{"debug", "warn"} {
		if err := os.WriteFile(path, []byte(`{"debug":true,"log-level":"`+level+`"}`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := applyDockerDebug(false, true, func(bool) error { return nil }, nil); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		var config map[string]any
		if err != nil || json.Unmarshal(got, &config) != nil || config["log-level"] != level || config["debug"] != false {
			t.Fatalf("unexpected configuration: %s", got)
		}
	}
}

func TestDockerDebugSync(t *testing.T) {
	path := debugTestPath(t)
	// No file yet. Enable debug, then simulate a manual edit pending reload.
	reloads := 0
	reload := func(want bool) error {
		reloads++
		if !want {
			t.Fatal("unexpected disable")
		}
		return nil
	}
	if err := applyDockerDebug(true, false, reload, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"debug":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := applyDockerDebug(true, true, reload, nil); err != nil {
		t.Fatal(err)
	}
	conf, err := readDockerDaemonConfig()
	if err != nil || conf["debug"] != true || reloads != 1 {
		t.Fatalf("config=%v reloads=%d err=%v", conf, reloads, err)
	}
}

func TestDockerDebugRecoveryFailure(t *testing.T) {
	path := debugTestPath(t)
	failed := errors.New("recovery failed")
	for _, failReload := range []bool{true, false} {
		err := applyDockerDebug(true, false, func(want bool) error {
			if want {
				return context.DeadlineExceeded
			}
			if failReload {
				return failed
			}
			return nil
		}, func() error { return failed })
		failure, ok := err.(buserr.BusinessError)
		if !ok || failure.Msg != "ErrDockerDebugRecovery" || !errors.Is(failure.Err, failed) || !errors.Is(failure.Err, context.DeadlineExceeded) {
			t.Fatal("lost recovery error")
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("original absence not restored")
		}
	}
}

func TestDockerDebugEmptyLogLevel(t *testing.T) {
	path := debugTestPath(t)
	if err := os.WriteFile(path, []byte(`{"log-level":""}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := applyDockerDebug(true, false, func(bool) error { return nil }, nil); err != nil {
		t.Fatal("empty log-level should use Docker defaults")
	}
	conf, err := readDockerDaemonConfig()
	if err != nil || conf["debug"] != true || conf["log-level"] != "" {
		t.Fatalf("config=%v err=%v", conf, err)
	}
}
