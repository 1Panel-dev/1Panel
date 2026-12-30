package service

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/1Panel-dev/1Panel/agent/constant"
)

// A nil image means that the file does not exist. Callers hold websiteListenMutation
// from the initial reads until the files and running configuration are committed.
type pathAuthFileChange = websiteFileChange

type websiteFileChange struct {
	path          string
	before, after []byte
}

func applyPathAuthFiles(changes []pathAuthFileChange, operate func(string) error) error {
	return applyPathAuthFilesAndCommit(changes, operate, nil)
}

func applyPathAuthFilesAndCommit(changes []pathAuthFileChange, operate func(string) error, commit func() error) error {
	return applyWebsiteFiles(changes, operate, commit, "path authentication")
}

func applyWebsiteFiles(changes []websiteFileChange, operate func(string) error, commit func() error, scope string) (err error) {
	type appliedFile struct {
		change websiteFileChange
		info   os.FileInfo
	}
	var applied []appliedFile
	reloadAttempted := false
	defer func() {
		if err == nil || len(applied) == 0 {
			return
		}
		var recoveryErr error
		for i := len(applied) - 1; i >= 0; i-- {
			file := applied[i]
			if restoreErr := replacePathAuthFile(file.change.path, file.change.before, file.info); restoreErr != nil {
				recoveryErr = errors.Join(recoveryErr, fmt.Errorf("restore %s: %w", file.change.path, restoreErr))
			}
		}
		if reloadAttempted && recoveryErr != nil {
			recoveryErr = fmt.Errorf("recovery reload skipped because original files could not be restored: %w", recoveryErr)
		} else if reloadAttempted {
			if checkErr := operate(constant.NginxCheck); checkErr != nil {
				recoveryErr = errors.Join(recoveryErr, fmt.Errorf("check restored configuration: %w", checkErr))
			} else if reloadErr := operate(constant.NginxReload); reloadErr != nil {
				recoveryErr = errors.Join(recoveryErr, fmt.Errorf("reload restored configuration: %w", reloadErr))
			}
		}
		switch {
		case recoveryErr != nil:
			err = errors.Join(err, recoveryErr)
		case reloadAttempted:
			err = fmt.Errorf("%w (original files restored and configuration reloaded)", err)
		default:
			err = fmt.Errorf("%w (original files restored)", err)
		}
	}()
	for _, change := range changes {
		if (change.before == nil) == (change.after == nil) && bytes.Equal(change.before, change.after) {
			continue
		}
		info, statErr := os.Lstat(change.path)
		switch {
		case errors.Is(statErr, os.ErrNotExist):
			if change.before != nil {
				return fmt.Errorf("configuration disappeared: %s", change.path)
			}
		case statErr != nil:
			return statErr
		default:
			if !info.Mode().IsRegular() || change.before == nil {
				return fmt.Errorf("unexpected existing file: %s", change.path)
			}
			current, readErr := os.ReadFile(change.path)
			if readErr != nil {
				return readErr
			}
			if !bytes.Equal(current, change.before) {
				return fmt.Errorf("file changed while preparing configuration: %s", change.path)
			}
		}
		if err = replacePathAuthFile(change.path, change.after, info); err != nil {
			return err
		}
		applied = append(applied, appliedFile{change, info})
	}
	if len(applied) > 0 {
		if err = operate(constant.NginxCheck); err != nil {
			return fmt.Errorf("check %s configuration: %w", scope, err)
		}
		reloadAttempted = true
		if err = operate(constant.NginxReload); err != nil {
			return fmt.Errorf("reload %s configuration: %w", scope, err)
		}
	}
	if commit != nil {
		return commit()
	}
	return nil
}

func replacePathAuthFile(name string, data []byte, original os.FileInfo) error {
	if data == nil {
		return os.Remove(name)
	}
	f, err := os.CreateTemp(filepath.Dir(name), ".1panel-path-auth-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	mode := os.FileMode(constant.FilePerm)
	if original != nil {
		mode = original.Mode().Perm()
		current, err := f.Stat()
		if err != nil {
			return err
		}
		old := original.Sys().(*syscall.Stat_t)
		newOwner := current.Sys().(*syscall.Stat_t)
		if old.Uid != newOwner.Uid || old.Gid != newOwner.Gid {
			if err = f.Chown(int(old.Uid), int(old.Gid)); err != nil {
				return err
			}
		}
	}
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Chmod(mode); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), name)
}
