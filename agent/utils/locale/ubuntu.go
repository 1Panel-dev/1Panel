package locale

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
)

func isUbuntu() bool {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if id, ok := strings.CutPrefix(line, "ID="); ok {
			return strings.Trim(id, "\"' ") == "ubuntu"
		}
	}
	return false
}

var packLocale = regexp.MustCompile(`^([a-z]{2,3})_([A-Z]{2})\.UTF-8(?:@[a-zA-Z0-9_-]+)?$`)

func languagePack(name string) string {
	parts := packLocale.FindStringSubmatch(name)
	if parts == nil {
		return ""
	}
	lang := parts[1]
	if lang == "zh" {
		switch parts[2] {
		case "CN", "SG":
			lang = "zh-hans"
		case "TW", "HK", "MO":
			lang = "zh-hant"
		default:
			return ""
		}
	}
	return "language-pack-" + lang
}

// A language pack can serve several regional locales.
func missingPacks(ctx context.Context, names []string) (map[string]string, error) {
	byPackage := make(map[string][]string)
	for _, name := range names {
		if pkg := languagePack(name); pkg != "" {
			byPackage[pkg] = append(byPackage[pkg], name)
		}
	}
	if len(byPackage) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	args := append([]string{"policy"}, slices.Sorted(maps.Keys(byPackage))...)
	out, err := packageOutput(cmd.NewCommandMgr(cmd.WithContext(ctx), cmd.WithEnv("LC_ALL=C")), "apt-cache", args...)
	if err != nil {
		return nil, errors.New("could not query language packages")
	}

	missing := map[string]string{}
	var pkg string
	var absent bool
	for line := range strings.SplitSeq(out, "\n") {
		if line == "" {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			pkg, _, _ = strings.Cut(line, ":")
			absent = false
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		switch fields[0] {
		case "Installed:":
			absent = fields[1] == "(none)"
		case "Candidate:":
			if absent && fields[1] != "(none)" {
				for _, name := range byPackage[pkg] {
					missing[name] = pkg
				}
			}
		}
	}
	return missing, nil
}

// The package post-install script can generate the locale itself.
func installUbuntuPack(ctx context.Context, name string, exists bool) (bool, error) {
	missing, err := missingPacks(ctx, []string{name})
	if err != nil && exists {
		return false, err
	}
	pkg := missing[name]
	if pkg == "" {
		if exists {
			return false, ErrInvalid
		}
		return false, nil
	}
	if err := installLanguagePack(ctx, pkg); err != nil {
		return false, err
	}
	names, err := installed(ctx)
	if err != nil {
		return false, err
	}
	generated := slices.Contains(names, name)
	if exists && !generated {
		return false, fmt.Errorf("locale %s missing after installing %s", name, pkg)
	}
	return generated, nil
}

var debVersion = regexp.MustCompile(`^[0-9][A-Za-z0-9.+:~-]*$`)
var packName = regexp.MustCompile(`^language-pack-([a-z]{2,3}|zh-hans|zh-hant)$`)

func installLanguagePack(ctx context.Context, pkg string) error {
	if !packName.MatchString(pkg) {
		return ErrInvalid
	}
	executor := cmd.NewCommandMgr(cmd.WithContext(ctx), cmd.WithEnv("DEBIAN_FRONTEND=noninteractive", "LC_ALL=C"))
	args := []string{"--no-remove", "--no-install-recommends", "--no-upgrade", "install"}
	plan, err := packageOutput(executor, "apt-get", append(append([]string{"--simulate"}, args...), pkg)...)
	if err != nil {
		return ErrTransaction
	}
	planned := false
	// Explicitly request only the reviewed versions. Any additional dependency
	// would require confirmation and is rejected by --trivial-only.
	args = append([]string{"--trivial-only"}, args...)
	for line := range strings.SplitSeq(plan, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "Remv", "Purg":
			return ErrTransaction
		case "Inst", "Conf":
			if len(fields) < 2 {
				return ErrTransaction
			}
			name, _, _ := strings.Cut(fields[1], ":")
			if name != pkg && name != pkg+"-base" {
				return ErrTransaction
			}
			if fields[0] == "Inst" {
				if len(fields) < 3 || !strings.HasPrefix(fields[2], "(") {
					return ErrTransaction
				}
				version := strings.Trim(fields[2], "()")
				if !debVersion.MatchString(version) {
					return ErrTransaction
				}
				args = append(args, name+"="+version)
				planned = planned || name == pkg
			}
		}
	}
	if !planned {
		return ErrTransaction
	}
	if err := run(executor, "apt-get", args...); err != nil {
		return err
	}
	status, err := executor.RunWithStdout("dpkg-query", "-W", "-f=${db:Status-Status}", pkg)
	if err != nil {
		return errors.New("could not verify language package")
	}
	if strings.TrimSpace(status) != "installed" {
		return fmt.Errorf("%s was not installed", pkg)
	}
	return nil
}
