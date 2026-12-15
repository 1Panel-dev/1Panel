package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/constant"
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
		})
		if err != nil || !called {
			t.Fatalf("reload=%v, err=%v", called, err)
		}
	}
}

func TestDockerDebugRejectInvalid(t *testing.T) {
	path := debugTestPath(t)
	for _, input := range []string{"{", "null", `{"debug":"false"}`, `{"log-level":"warn"}`} {
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		err := applyDockerDebug(true, false, func(bool) error { t.Fatal("unexpected reload"); return nil })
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
		})
		got, readErr := os.ReadFile(path)
		if !errors.Is(err, failed) || calls != 2 || string(got) != original || os.IsNotExist(readErr) != (original == "") {
			t.Fatalf("rollback: %q, %v, %v", got, readErr, err)
		}
	}
}
