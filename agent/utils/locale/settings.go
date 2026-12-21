package locale

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
)

type settings map[string]string

var categoryKeys = strings.Fields("LANG LANGUAGE LC_ALL LC_MESSAGES LC_CTYPE LC_TIME LC_NUMERIC LC_MONETARY LC_COLLATE LC_PAPER LC_NAME LC_ADDRESS LC_TELEPHONE LC_MEASUREMENT LC_IDENTIFICATION")
var preference = regexp.MustCompile(`^[A-Za-z0-9_.@-]+(:[A-Za-z0-9_.@-]+)*$`)

func localeFile() string {
	if cmd.Which("update-locale") {
		if _, err := os.Stat("/etc/default/locale"); !os.IsNotExist(err) {
			return "/etc/default/locale"
		}
		if _, err := os.Stat("/etc/locale.conf"); os.IsNotExist(err) {
			return "/etc/default/locale"
		}
	}
	return "/etc/locale.conf"
}

const maxConfigSize = 1 << 20

func readLimited(f *os.File) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(f, maxConfigSize+1))
	if len(data) > maxConfigSize {
		return nil, errors.New("locale configuration too large")
	}
	return data, err
}

func readConfig(file string) ([]byte, error) {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() {
		return nil, errors.New("expected regular locale file")
	}
	return readLimited(f)
}

// Interpret only literal locale assignments. Never source configuration in a shell.
func readSettings(file string) (settings, error) {
	data, err := readConfig(file)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return parseSettings(data)
}

func parseSettings(data []byte) (settings, error) {
	cfg := settings{}
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		key = strings.TrimSpace(key)
		if !slices.Contains(categoryKeys, key) {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[0] == value[len(value)-1] {
			value = value[1 : len(value)-1]
		}
		if !ok || len(value) > 256 || (value != "" && !valid.MatchString(value) && !(key == "LANGUAGE" && preference.MatchString(value))) {
			return nil, errors.New("unsupported locale assignment: " + key)
		}
		if value == "" {
			delete(cfg, key)
		} else {
			cfg[key] = canonical(value)
		}
	}
	return cfg, nil
}

var systemFiles = []string{"/etc/locale.conf", "/etc/default/locale", "/etc/sysconfig/i18n", "/etc/environment"}

func (cfg settings) current(primary string) string {
	if cfg["LANG"] != "" {
		return cfg["LANG"]
	}
	for _, file := range systemFiles {
		if file == primary {
			continue
		}
		if other, err := readSettings(file); err == nil && other["LANG"] != "" {
			return other["LANG"]
		}
	}
	// Only use process defaults for display, never to verify a write.
	if lang := os.Getenv("LANG"); valid.MatchString(lang) {
		return canonical(lang)
	}
	return "C"
}

func Current() string {
	file := localeFile()
	cfg, _ := readSettings(file)
	return cfg.current(file)
}

func (cfg settings) overrides() settings {
	out := settings{}
	for _, key := range []string{"LANGUAGE", "LC_ALL", "LC_MESSAGES", "LC_CTYPE"} {
		if v := cfg[key]; v != "" {
			out[key] = v
		}
	}
	return out
}

func (cfg settings) conflicts(target string) settings {
	out := cfg.overrides()
	for key, v := range out {
		if v == target || (key == "LC_CTYPE" && utf8.MatchString(v) && utf8.MatchString(target)) {
			delete(out, key)
		}
	}
	return out
}

// Other login configuration is outside the scope of a system locale update.
func checkOtherSettings(file, target string, files []string) error {
	primary, _ := os.Stat(file)
	for _, other := range files {
		if other == file {
			continue
		}
		if stat, err := os.Stat(other); err == nil && primary != nil && os.SameFile(primary, stat) {
			continue
		}
		cfg, err := readSettings(other)
		if err != nil {
			return err
		}
		if (cfg["LANG"] != "" && cfg["LANG"] != target) || len(cfg.conflicts(target)) > 0 {
			return ErrConflict
		}
	}
	return nil
}

func writeSettings(ctx context.Context, file string, from, to settings) error {
	executor := cmd.NewCommandMgr(cmd.WithContext(ctx))
	if cmd.Which("update-locale") {
		args := []string{"--locale-file", file}
		for _, key := range categoryKeys {
			if from[key] == to[key] {
				continue
			}
			if to[key] == "" {
				args = append(args, key)
			} else {
				args = append(args, key+"="+to[key])
			}
		}
		if len(args) == 2 {
			return nil
		}
		return run(executor, "update-locale", args...)
	}
	args := []string{"set-locale"}
	for _, key := range categoryKeys {
		if to[key] != "" {
			args = append(args, key+"="+to[key])
		}
	}
	if len(args) == 1 {
		args = append(args, "LANG=")
	}
	return run(executor, "localectl", args...)
}

func switchLanguage(ctx context.Context, file, target string, confirmed settings, otherFiles []string) error {
	before, err := readSettings(file)
	if err != nil {
		return err
	}
	conflicts := before.conflicts(target)
	if !maps.Equal(conflicts, confirmed) {
		return ErrConflict
	}
	if err := checkOtherSettings(file, target, otherFiles); err != nil {
		return err
	}
	want := maps.Clone(before)
	want["LANG"] = target
	for key := range conflicts {
		delete(want, key)
	}
	writeErr := writeSettings(ctx, file, before, want)
	snapshot, err := readConfig(file)
	if err != nil {
		return errors.Join(ErrRollback, writeErr, err)
	}
	after, err := parseSettings(snapshot)
	if err != nil {
		return errors.Join(ErrRollback, writeErr, err)
	}
	if maps.Equal(after, want) && writeErr == nil {
		names, e := installed(ctx)
		if e == nil && slices.Contains(names, target) && checkOtherSettings(file, target, otherFiles) == nil {
			return nil
		}
	}
	failure := errors.Join(writeErr, errors.New("locale switch could not be verified"))
	if maps.Equal(after, before) {
		return failure
	}
	// Partial changes may belong to another writer. Never merge or overwrite them.
	if !maps.Equal(after, want) {
		return errors.Join(failure, ErrRollback)
	}
	return errors.Join(failure, rollbackSettings(file, snapshot, after, before))
}

func rollbackSettings(file string, snapshot []byte, after, before settings) error {
	current, err := readConfig(file)
	if err != nil || !bytes.Equal(snapshot, current) {
		return ErrRollback
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := writeSettings(ctx, file, after, before); err != nil {
		return errors.Join(ErrRollback, err)
	}
	restored, err := readSettings(file)
	if err != nil || !maps.Equal(restored, before) {
		return ErrRollback
	}
	return nil
}
