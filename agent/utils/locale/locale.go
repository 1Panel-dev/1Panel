// Package locale manages the node's system LANG, independently of the panel UI.
package locale

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
)

type Info struct {
	PackQueryFailed bool                `json:"packQueryFailed,omitempty"`
	MissingPacks    map[string]string   `json:"missingPacks,omitempty"`
	Current         string              `json:"current"`
	Installed       []string            `json:"installed"`
	Conflicts       map[string]settings `json:"conflicts,omitempty"`
}

var (
	mutation       sync.Mutex
	localeName     = regexp.MustCompile(`^(?:C|[a-z]{2,3}(?:_[A-Z]{2}|_[0-9]{3})?)\.(?i:utf-?8)(?:@[a-zA-Z0-9_-]+)?$`)
	rpmLang        = regexp.MustCompile(`^[a-z]{2,3}$`)
	ErrInvalid     = errors.New("invalid or unavailable locale")
	ErrBusy        = errors.New("locale operation in progress")
	ErrConflict    = errors.New("locale settings changed or conflict")
	ErrRollback    = errors.New("check system locale configuration")
	ErrTransaction = errors.New("unexpected package transaction")

	valid = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.@-]*$`)
	utf8  = regexp.MustCompile(`(?i)\.utf-?8($|@)`)
)

func canonical(name string) string {
	return utf8.ReplaceAllString(name, ".UTF-8$1")
}

func selectable(name string) bool {
	return len(name) <= 96 && (name == "C" || name == "POSIX" || localeName.MatchString(name))
}

// Package manager output can contain repository credentials. Do not return it to the client.
func run(executor *cmd.CommandHelper, name string, args ...string) error {
	if err := executor.RunWithWriters(io.Discard, io.Discard, name, args...); err != nil {
		return fmt.Errorf("%s failed", name)
	}
	return nil
}

func installed(ctx context.Context) ([]string, error) {
	out, err := cmd.NewCommandMgr(cmd.WithContext(ctx)).RunWithStdout("locale", "-a")
	if err != nil {
		return nil, errors.New("could not list installed locales")
	}
	names := []string{}
	for _, name := range strings.Fields(out) {
		if selectable(name) {
			names = append(names, canonical(name))
		}
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

type localeOption struct {
	Charset string
	Package string
}

func parseSupported(data string) map[string]localeOption {
	options := map[string]localeOption{}
	for line := range strings.SplitSeq(data, "\n") {
		fields := strings.Fields(strings.TrimLeft(line, " #\t"))
		if len(fields) == 2 && localeName.MatchString(fields[0]) && (strings.EqualFold(fields[1], "UTF-8") || strings.EqualFold(fields[1], "UTF8")) {
			options[canonical(fields[0])] = localeOption{Charset: "UTF-8"}
		}
	}
	return options
}

// RPM systems often ship language packs without localedef sources. Read
// their file lists from repository metadata without installing anything.
func rpmOptions(files string) map[string]localeOption {
	list := map[string]localeOption{}
	for line := range strings.SplitSeq(files, "\n") {
		path, ok := strings.CutPrefix(line, "/usr/lib/locale/")
		if !ok {
			continue
		}
		name, _, _ := strings.Cut(path, "/")
		lang, _, hasRegion := strings.Cut(name, "_")
		if hasRegion && localeName.MatchString(name) && rpmLang.MatchString(lang) {
			list[canonical(name)] = localeOption{Package: "glibc-langpack-" + lang}
		}
	}
	return list
}

func supported(ctx context.Context) (map[string]localeOption, error) {
	var queryErr error
	for _, file := range []string{"/usr/share/i18n/SUPPORTED", "/etc/locale.gen"} {
		if data, err := readConfig(file); err == nil {
			if list := parseSupported(string(data)); len(list) > 0 {
				return list, nil
			}
		} else if !os.IsNotExist(err) {
			queryErr = err
		}
	}
	if cmd.Which("dnf") {
		query, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		data, err := packageOutput(cmd.NewCommandMgr(cmd.WithContext(query)), "dnf", "-q", "repoquery", "--list", "glibc-langpack-*")
		if err != nil {
			queryErr = err
		} else if list := rpmOptions(data); len(list) > 0 {
			return list, nil
		}
	}
	list := map[string]localeOption{}
	entries, err := os.ReadDir("/usr/share/i18n/locales")
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if valid.MatchString(name) && strings.Contains(name, "_") && !strings.HasPrefix(name, "i18n") {
			base, modifier, hasModifier := strings.Cut(name, "@")
			name = base + ".UTF-8"
			if hasModifier {
				name += "@" + modifier
			}
			list[name] = localeOption{Charset: "UTF-8"}
		}
	}
	if len(list) == 0 && queryErr != nil {
		return nil, errors.New("could not query supported locales")
	}
	return list, nil
}

func Load() (Info, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	names, err := installed(ctx)
	if err != nil {
		return Info{}, err
	}
	file := localeFile()
	cfg, err := readSettings(file)
	if err != nil {
		return Info{}, err
	}
	info := Info{Current: cfg.current(file), Installed: names, Conflicts: map[string]settings{}}
	for _, name := range names {
		if conflicts := cfg.conflicts(name); len(conflicts) > 0 {
			info.Conflicts[name] = conflicts
		}
	}
	if isUbuntu() {
		// Package metadata failures must not prevent switching installed locales.
		info.MissingPacks, err = missingPacks(ctx, names)
		info.PackQueryFailed = err != nil
	}
	return info, nil
}

func Options() ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	names := []string{}
	list, err := supported(ctx)
	if err != nil {
		return nil, err
	}
	for name := range list {
		if selectable(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, nil
}

func Apply(action, value string, confirmed map[string]string) error {
	if !mutation.TryLock() {
		return ErrBusy
	}
	defer mutation.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
	defer cancel()
	if !selectable(value) {
		return ErrInvalid
	}
	names, err := installed(ctx)
	if err != nil {
		return err
	}
	exists := slices.Contains(names, value)
	switch action {
	case "switch":
		if !exists {
			return ErrInvalid
		}
		return switchLanguage(ctx, localeFile(), value, confirmed, systemFiles)
	case "install":
		return install(ctx, value, exists)
	default:
		return ErrInvalid
	}
}

func install(ctx context.Context, name string, exists bool) error {
	var source localeOption
	if !exists {
		var ok bool
		list, err := supported(ctx)
		if err != nil {
			return err
		}
		source, ok = list[name]
		if !ok {
			return ErrInvalid
		}
	}
	if isUbuntu() {
		done, err := installUbuntuPack(ctx, name, exists)
		if err != nil || done {
			return err
		}
	} else if exists {
		return ErrInvalid
	}
	return generate(ctx, name, source)
}

func installAndVerify(ctx context.Context, name, program string, args ...string) error {
	if err := run(cmd.NewCommandMgr(cmd.WithContext(ctx)), program, args...); err != nil {
		return err
	}
	names, err := installed(ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(names, name) {
		return errors.New("locale generation did not produce " + name)
	}
	return nil
}

func generate(ctx context.Context, name string, option localeOption) error {
	if option.Package != "" {
		lang, _, _ := strings.Cut(name, "_")
		if !rpmLang.MatchString(lang) || option.Package != "glibc-langpack-"+lang {
			return ErrInvalid
		}
		return installRPM(ctx, name, option.Package)
	}
	charset := option.Charset
	if charset != "UTF-8" {
		return ErrInvalid
	}
	const file = "/etc/locale.gen"
	// Some implementations rebuild the archive even for unknown options.
	// Inspect the installed script without executing it as a capability probe.
	if path, err := exec.LookPath("locale-gen"); err == nil {
		script, _ := readConfig(path)
		if bytes.Contains(script, []byte("--keep-existing")) {
			data, err := readConfig(file)
			if err == nil {
				return generateFromFile(ctx, file, data, name, charset)
			}
			if !os.IsNotExist(err) {
				return err
			}
		}
	}
	source := strings.Replace(name, ".UTF-8", "", 1)
	return installAndVerify(ctx, name, "localedef", "-i", source, "-f", charset, name)
}

func generateFromFile(ctx context.Context, file string, data []byte, name, charset string) error {
	f, err := os.OpenFile(file, os.O_APPEND|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	original, statErr := f.Stat()
	if statErr != nil || !original.Mode().IsRegular() || original.Size() != int64(len(data)) {
		return errors.Join(ErrConflict, statErr, f.Close())
	}
	current, err := readLimited(f)
	if err != nil || !bytes.Equal(current, data) {
		return errors.Join(ErrConflict, err, f.Close())
	}
	entry := "\n" + name + " " + charset + "\n"
	for line := range strings.SplitSeq(string(current), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && canonical(fields[0]) == name && fields[1] == charset {
			entry = ""
			break
		}
	}
	var n int
	if entry != "" {
		n, err = io.WriteString(f, entry)
		err = errors.Join(err, f.Sync())
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		err = installAndVerify(ctx, name, "locale-gen", "--keep-existing")
	}
	if err == nil || n == 0 {
		return err
	}
	// Reopen after generation and never truncate a replaced or edited file.
	rollback, e := os.OpenFile(file, os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return errors.Join(ErrRollback, err, e)
	}
	stat, e := rollback.Stat()
	if e != nil || !os.SameFile(original, stat) {
		return errors.Join(ErrRollback, err, errors.New("locale.gen replaced, skipped rollback"), e, rollback.Close())
	}
	after, e := readLimited(rollback)
	if e == nil && string(after) != string(data)+entry[:n] {
		e = errors.New("locale.gen changed, skipped rollback")
	}
	if e == nil {
		e = rollback.Truncate(int64(len(data)))
	}
	if restoreErr := errors.Join(e, rollback.Sync(), rollback.Close()); restoreErr != nil {
		return errors.Join(ErrRollback, err, restoreErr)
	}
	return err
}
