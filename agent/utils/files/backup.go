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

	if _, err := io.CopyN(out, newContextReader(ctx, in), info.Size()); err != nil {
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
	free, err := availableBytes(filepath.Dir(dst))
	if err != nil {
		return err
	}
	if uint64(size) > free {
		return fmt.Errorf("%s: %w", dst, unix.ENOSPC)
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.CopyN(out, newContextReader(ctx, src), size)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func availableBytes(dir string) (uint64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return 0, err
	}
	return uint64(stat.Bavail) * uint64(stat.Bsize), nil
}

// Only count known inputs. Walking a tree twice is expensive and filepath
// patterns cannot predict which entries tar will exclude. The extraction
// process reports write failures before the archive can be published.
func checkStageSpace(ctx context.Context, dir string, sources []string) error {
	free, err := availableBytes(dir)
	if err != nil {
		return err
	}
	for _, src := range sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := os.Lstat(src)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if uint64(info.Size()) > free {
			return fmt.Errorf("backup staging directory %s: %w", dir, unix.ENOSPC)
		}
		free -= uint64(info.Size())
	}
	return nil
}
