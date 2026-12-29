package files

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

func BackupFile(ctx context.Context, source string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	parent, name := filepath.Split(source)
	dir, err := os.OpenRoot(parent)
	if err != nil {
		return "", err
	}
	defer dir.Close()

	info, err := dir.Lstat(name)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", buserr.New("ErrFileBackupNotRegular")
	}
	in, err := dir.OpenFile(name, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer in.Close()
	current, err := in.Stat()
	if err != nil {
		return "", err
	}
	if !current.Mode().IsRegular() || !os.SameFile(info, current) {
		return "", buserr.New("ErrFileBackupSourceChanged")
	}
	info = current

	stageName := ".1panel-file-backup-" + uuid.NewString()
	if err := dir.Mkdir(stageName, 0700); err != nil {
		return "", err
	}
	defer dir.Remove(stageName)
	stage, err := dir.OpenRoot(stageName)
	if err != nil {
		return "", err
	}
	defer stage.Close()
	const tempName = "file"
	out, err := stage.OpenFile(tempName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	defer stage.Remove(tempName)
	defer out.Close()

	if _, err := io.CopyN(out, NewContextReader(ctx, in), info.Size()); err != nil {
		return "", err
	}
	current, err = in.Stat()
	if err != nil {
		return "", err
	}
	if current.Size() != info.Size() || current.Mode() != info.Mode() || !current.ModTime().Equal(info.ModTime()) {
		return "", buserr.New("ErrFileBackupSourceChanged")
	}
	if err := preserveBackupMetadata(out, in, info); err != nil {
		return "", err
	}
	if err := stage.Chtimes(tempName, info.ModTime(), info.ModTime()); err != nil {
		return "", err
	}
	if err := out.Sync(); err != nil {
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}

	base := name + ".bak"
	staged := filepath.Join(stageName, tempName)
	for suffix := 0; ; suffix++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		target := base
		if suffix > 0 {
			target = fmt.Sprintf("%s.%d", base, suffix)
		}
		err := dir.Link(staged, target)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		return parent + target, nil
	}
}

func preserveBackupMetadata(out, in *os.File, info os.FileInfo) error {
	if owner, ok := info.Sys().(*syscall.Stat_t); ok {
		outputInfo, err := out.Stat()
		if err != nil {
			return err
		}
		outputOwner := outputInfo.Sys().(*syscall.Stat_t)
		if outputOwner.Uid != owner.Uid || outputOwner.Gid != owner.Gid {
			if err := out.Chown(int(owner.Uid), int(owner.Gid)); err != nil {
				return err
			}
		}
	}
	if err := out.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	return copyFileXattrs(int(in.Fd()), int(out.Fd()), "security.capability")
}

// CopyBackupSnapshot copies a fixed prefix from an already verified log descriptor.
func CopyBackupSnapshot(ctx context.Context, src *os.File, dst string, size int64) error {
	if err := checkBackupInput(ctx, filepath.Dir(dst), uint64(size)); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.CopyN(out, NewContextReader(ctx, src), size)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return checkBackupOutput(ctx, filepath.Dir(dst), err)
}

type backupSpaceKey struct{}
type spaceCheck func(string, uint64, error) error

func WithBackupSpaceCheck(ctx context.Context, check func(string, uint64, error) error) context.Context {
	return context.WithValue(ctx, backupSpaceKey{}, spaceCheck(check))
}

func checkBackupInput(ctx context.Context, dir string, required uint64) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		if check, ok := ctx.Value(backupSpaceKey{}).(spaceCheck); ok {
			return check(dir, required, nil)
		}
	}
	return checkBackupSpace(dir, required)
}

// Check before removing partial output: cleanup can hide a full filesystem.
func checkBackupOutput(ctx context.Context, dir string, err error) error {
	if ctx != nil && ctx.Err() == nil {
		if check, ok := ctx.Value(backupSpaceKey{}).(spaceCheck); ok {
			return check(dir, 0, err)
		}
	}
	return err
}

// Count known file sizes without walking entire trees before staging.
func checkBackupSpace(dir string, required uint64) error {
	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return err
	}
	if required > uint64(stat.Bavail)*uint64(stat.Bsize) {
		return fmt.Errorf("%s: %w", dir, unix.ENOSPC)
	}
	return nil
}
