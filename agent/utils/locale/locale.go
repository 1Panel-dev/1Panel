// Package locale manages the node's system LANG, independently of the panel UI.
package locale

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
)

type Info struct {
	MissingPacks map[string]string `json:"missingPacks,omitempty"`
	Current      string            `json:"current"`
	Installed    []string          `json:"installed"`
	CanExecute   bool              `json:"canExecute"`
}

var (
	mutation sync.Mutex
	valid    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.@-]*$`)
	utf8     = regexp.MustCompile(`(?i)\.utf-?8($|@)`)
)

func canonical(name string) string {
	return utf8.ReplaceAllString(name, ".UTF-8$1")
}

func configured(content string) string {
	for line := range strings.SplitSeq(content, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.TrimSpace(key) != "LANG" {
			continue
		}
		name := strings.Trim(strings.TrimSpace(value), "'\"")
		if valid.MatchString(name) {
			return canonical(name)
		}
	}
	return ""
}

func Current() string {
	for _, file := range []string{"/etc/locale.conf", "/etc/default/locale", "/etc/sysconfig/i18n", "/etc/environment"} {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		if lang := configured(string(data)); lang != "" {
			return lang
		}
	}
	if lang := os.Getenv("LANG"); valid.MatchString(lang) {
		return canonical(lang)
	}
	return "C"
}

func selectable(name string) bool {
	return name == "C" || name == "POSIX" || (valid.MatchString(name) && utf8.MatchString(name))
}

// Keep the end of command output, including errors, without buffering package manager logs.
type tail []byte

func (t *tail) Write(p []byte) (int, error) {
	const limit = 16384
	n := len(p)
	if n >= limit {
		*t = append((*t)[:0], p[n-limit:]...)
	} else {
		if drop := len(*t) + n - limit; drop > 0 {
			*t = (*t)[drop:]
		}
		*t = append(*t, p...)
	}
	return n, nil
}

func run(executor *cmd.CommandHelper, name string, args ...string) (string, error) {
	var out tail
	if err := executor.RunWithWriters(&out, &out, name, args...); err != nil {
		return "", fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func installed(ctx context.Context) ([]string, error) {
	out, err := cmd.NewCommandMgr(cmd.WithContext(ctx)).RunWithStdout("locale", "-a")
	if err != nil {
		return nil, err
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

// Map each advertised locale to its actual charmap, including non-UTF-8 entries.
func parseSupported(data string) map[string]string {
	options := map[string]string{}
	for line := range strings.SplitSeq(data, "\n") {
		fields := strings.Fields(strings.TrimLeft(line, " #\t"))
		if len(fields) == 2 && (strings.Contains(fields[0], "_") || strings.HasPrefix(fields[0], "C.")) && valid.MatchString(fields[0]) && valid.MatchString(fields[1]) {
			options[canonical(fields[0])] = fields[1]
		}
	}
	return options
}

// RPM systems often ship language packs without localedef sources. Read
// their file lists from repository metadata without installing anything.
func rpmOptions(files string) map[string]string {
	list := map[string]string{}
	for line := range strings.SplitSeq(files, "\n") {
		path, ok := strings.CutPrefix(line, "/usr/lib/locale/")
		if !ok {
			continue
		}
		name, _, _ := strings.Cut(path, "/")
		lang, _, hasRegion := strings.Cut(name, "_")
		if hasRegion && valid.MatchString(name) && len(lang) <= 3 && valid.MatchString(lang) {
			list[canonical(name)] = "glibc-langpack-" + lang
		}
	}
	return list
}

func supported(ctx context.Context) map[string]string {
	for _, file := range []string{"/usr/share/i18n/SUPPORTED", "/etc/locale.gen"} {
		if data, err := os.ReadFile(file); err == nil {
			if list := parseSupported(string(data)); len(list) > 0 {
				return list
			}
		}
	}
	if cmd.Which("dnf") {
		query, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		data, err := cmd.NewCommandMgr(cmd.WithContext(query)).RunWithStdout("dnf", "-q", "repoquery", "--list", "glibc-langpack-*")
		if err == nil {
			if list := rpmOptions(data); len(list) > 0 {
				return list
			}
		}
	}
	list := map[string]string{}
	entries, _ := os.ReadDir("/usr/share/i18n/locales")
	for _, entry := range entries {
		name := entry.Name()
		if valid.MatchString(name) && strings.Contains(name, "_") && !strings.HasPrefix(name, "i18n") {
			base, modifier, hasModifier := strings.Cut(name, "@")
			name = base + ".UTF-8"
			if hasModifier {
				name += "@" + modifier
			}
			list[name] = "UTF-8"
		}
	}
	return list
}

func Load() (Info, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	names, err := installed(ctx)
	if err != nil {
		return Info{}, err
	}
	info := Info{Current: Current(), Installed: names}
	if isUbuntu() && cmd.Which("apt-cache") {
		// Package metadata failures must not prevent switching installed locales.
		info.MissingPacks, _ = missingPacks(ctx, names)
	}
	return info, nil
}

func Options() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	names := []string{}
	for name := range supported(ctx) {
		if selectable(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func Apply(action, value string) (string, error) {
	if !mutation.TryLock() {
		return "", errors.New("another locale operation is running")
	}
	defer mutation.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
	defer cancel()
	if action == "command" {
		if strings.TrimSpace(value) == "" {
			return "", errors.New("empty command")
		}
		return run(cmd.NewCommandMgr(cmd.WithContext(ctx)), "/bin/sh", "-c", value)
	}
	if !selectable(value) {
		return "", errors.New("choose a UTF-8 locale, C or POSIX")
	}
	names, err := installed(ctx)
	if err != nil {
		return "", err
	}
	exists := slices.Contains(names, value)
	switch action {
	case "switch":
		if !exists {
			return "", errors.New("locale is not installed")
		}
		if cmd.Which("update-locale") {
			_, err = run(cmd.NewCommandMgr(cmd.WithContext(ctx)), "update-locale", "LANG="+value)
			return "", err
		}
		_, err = run(cmd.NewCommandMgr(cmd.WithContext(ctx)), "localectl", "set-locale", "LANG="+value)
		return "", err
	case "install":
		var source string
		if !exists {
			source = supported(ctx)[value]
			if source == "" {
				return "", errors.New("unsupported locale")
			}
		}
		var pack string
		if isUbuntu() {
			missing, err := missingPacks(ctx, []string{value})
			if err != nil {
				return "", err
			}
			pack = missing[value]
		}
		return "", install(ctx, value, source, pack, exists)
	default:
		return "", errors.New("invalid locale operation")
	}
}

func install(ctx context.Context, name, source, pack string, exists bool) error {
	if pack != "" {
		if err := installLanguagePack(ctx, pack); err != nil {
			return err
		}
		// The package post-install script may already have generated this locale.
		names, err := installed(ctx)
		if err != nil {
			return err
		}
		if slices.Contains(names, name) {
			return nil
		}
		if exists {
			return fmt.Errorf("locale %s missing after installing %s", name, pack)
		}
	} else if exists {
		return errors.New("locale already installed")
	}
	return generate(ctx, name, source)
}

func installAndVerify(ctx context.Context, name, program string, args ...string) error {
	if _, err := run(cmd.NewCommandMgr(cmd.WithContext(ctx)), program, args...); err != nil {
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

func generate(ctx context.Context, name, charset string) error {
	if strings.HasPrefix(charset, "glibc-langpack-") {
		return installAndVerify(ctx, name, "dnf", "-y", "install", charset)
	}
	const file = "/etc/locale.gen"
	if cmd.Which("locale-gen") {
		if data, err := os.ReadFile(file); err == nil {
			return generateFromFile(ctx, file, data, name, charset)
		}
	}
	source := strings.Replace(name, ".UTF-8", "", 1)
	return installAndVerify(ctx, name, "localedef", "-i", source, "-f", charset, name)
}

func generateFromFile(ctx context.Context, file string, data []byte, name, charset string) error {
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && canonical(fields[0]) == name && fields[1] == charset {
			return installAndVerify(ctx, name, "locale-gen")
		}
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	entry := "\n" + name + " " + charset + "\n"
	n, err := io.WriteString(f, entry)
	if err == nil {
		err = installAndVerify(ctx, name, "locale-gen")
	}
	if err == nil {
		return nil
	}
	// Only undo our append if the file still matches the expected contents.
	if _, seekErr := f.Seek(0, io.SeekStart); seekErr != nil {
		return errors.Join(err, seekErr)
	}
	after, readErr := io.ReadAll(f)
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	if string(after) != string(data)+entry[:n] {
		return errors.Join(err, errors.New("locale.gen changed, skipped rollback"))
	}
	return errors.Join(err, f.Truncate(int64(len(data))))
}
