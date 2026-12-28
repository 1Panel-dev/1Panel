package upgrade

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"

	"github.com/1Panel-dev/1Panel/core/utils/common"
)

var backupVersion = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+([.-][a-zA-Z0-9]+)*$`)

func IsBackupVersion(name string) bool {
	return name == "v2.nightly" || backupVersion.MatchString(name)
}

// ExpiredBackupVersions counts the protected rollback version toward the retention limit.
func ExpiredBackupVersions(names []string, copies int, protected string) ([]string, error) {
	if copies <= 0 {
		return nil, nil
	}
	var versions []string
	found := false
	for _, name := range names {
		if !IsBackupVersion(name) {
			continue
		}
		if name == protected {
			found = true
			continue
		}
		versions = append(versions, name)
	}
	if protected != "" {
		if !found {
			return nil, errors.New("current upgrade backup not found: " + protected)
		}
		copies--
	}
	if len(versions) <= copies {
		return nil, nil
	}
	sort.Slice(versions, func(i, j int) bool {
		return common.ComparePanelVersion(versions[i], versions[j])
	})
	return versions[copies:], nil
}

func OpenBackupDir(installDir string) (*os.Root, error) {
	root, err := os.OpenRoot(installDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.OpenRoot("1panel/tmp/upgrade")
}

func DropBackupCopies(installDir, backupCopies string) error {
	copies, err := strconv.Atoi(backupCopies)
	if err != nil || copies <= 0 {
		return nil
	}
	dir, err := OpenBackupDir(installDir)
	if err != nil {
		return err
	}
	defer dir.Close()
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return err
	}
	var names []string
	for _, item := range entries {
		if !item.IsDir() || !IsBackupVersion(item.Name()) {
			continue
		}
		info, err := dir.Lstat(path.Join(item.Name(), "original"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if info.IsDir() {
			names = append(names, item.Name())
		}
	}
	expired, err := ExpiredBackupVersions(names, copies, "")
	if err != nil {
		return err
	}
	var errs []error
	for _, version := range expired {
		if err := dir.RemoveAll(version); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
