package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/i18n"
	"github.com/1Panel-dev/1Panel/agent/utils/cloud_storage"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"golang.org/x/sys/unix"
)

const backupReserve = 1 << 30

func backupAvailable(dir string) (uint64, error) {
	dir = filepath.Clean(dir)
	links := 0
	var stat unix.Statfs_t
	for {
		err := unix.Statfs(dir, &stat)
		if err == nil {
			break
		}
		if !errors.Is(err, unix.ENOENT) {
			return 0, err
		}
		parent := filepath.Dir(dir)
		// A dangling link may point to a different filesystem than its parent.
		target, linkErr := os.Readlink(dir)
		if linkErr == nil {
			links++
			if links > 40 {
				return 0, unix.ELOOP
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(parent, target)
			}
			dir = filepath.Clean(target)
			continue
		}
		if !errors.Is(linkErr, unix.ENOENT) {
			return 0, linkErr
		}
		if parent == dir {
			return 0, err
		}
		dir = parent
	}
	if stat.Bsize <= 0 || uint64(stat.Bavail) > math.MaxUint64/uint64(stat.Bsize) {
		return 0, unix.EOVERFLOW
	}
	return uint64(stat.Bavail) * uint64(stat.Bsize), nil
}

func checkArchiveSpace(dir string, required uint64, writeErr error) error {
	_, err := probeArchiveSpace(dir, required, writeErr)
	return err
}

func probeArchiveSpace(dir string, required uint64, writeErr error) (uint64, error) {
	if task.IsNonRetryable(writeErr) || errors.Is(writeErr, context.Canceled) || errors.Is(writeErr, context.DeadlineExceeded) {
		return 0, writeErr
	}
	available, err := backupAvailable(dir)
	if err != nil {
		msg := i18n.GetMsgWithMap("ErrBackupDiskSpaceCheck", map[string]interface{}{"path": dir})
		return 0, task.NonRetryable(fmt.Errorf("%s: %w", msg, err))
	}
	if available <= backupReserve || available-backupReserve < required || errors.Is(writeErr, unix.ENOSPC) || errors.Is(writeErr, unix.EDQUOT) {
		details := map[string]interface{}{
			"path":      dir,
			"available": common.FormatBytes(available),
			"reserve":   common.FormatBytes(backupReserve),
		}
		if required > 0 {
			details["required"] = common.FormatBytes(required)
		}
		msg := i18n.GetMsgWithMap("ErrBackupDiskSpace", details)
		if writeErr != nil {
			return available, task.NonRetryable(fmt.Errorf("%s: %w", msg, writeErr))
		}
		return available, task.NonRetryable(errors.New(msg))
	}
	return available, writeErr
}

func backupCheckInterval(available uint64) time.Duration {
	if available <= 2*backupReserve {
		return 200 * time.Millisecond
	}
	return time.Second
}

func watchBackupSpace(parent context.Context, dir string, required uint64, write func(context.Context) error) (err error) {
	if err = parent.Err(); err != nil {
		return err
	}
	available, err := probeArchiveSpace(dir, required, nil)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		timer := time.NewTimer(backupCheckInterval(available))
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				free, checkErr := probeArchiveSpace(dir, 0, nil)
				if checkErr != nil {
					cancel(checkErr)
					return
				}
				timer.Reset(backupCheckInterval(free))
			}
		}
	}()
	defer func() {
		cancel(nil)
		<-done
		if cause := context.Cause(ctx); !task.IsNonRetryable(err) && task.IsNonRetryable(cause) {
			err = cause
		}
	}()
	err = write(files.WithBackupSpaceCheck(ctx, checkArchiveSpace))
	if ctx.Err() != nil {
		if err != nil {
			return err
		}
		return ctx.Err()
	}
	return checkArchiveSpace(dir, 0, err)
}

// Only scheduled LOCAL copies own their staging directory.
type scheduledLocal struct {
	cloud_storage.CloudStorageClient
	temp string
}

func (c *scheduledLocal) Upload(ctx context.Context, src, target string) (bool, error) {
	info, err := os.Stat(src)
	if err != nil {
		return false, err
	}
	dir := filepath.Dir(target)
	err = watchBackupSpace(ctx, dir, uint64(info.Size()), func(ctx context.Context) error {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		if _, err := os.Lstat(target); err == nil {
			return fmt.Errorf("backup destination unavailable: %s", target)
		} else if !os.IsNotExist(err) {
			return err
		}
		temp, err := os.MkdirTemp(dir, ".upload-")
		if err != nil {
			return err
		}
		c.temp = temp
		ok, err := c.CloudStorageClient.Upload(ctx, src, filepath.Join(temp, filepath.Base(target)))
		if err == nil && !ok {
			return fmt.Errorf("unconfirmed local copy: %s", target)
		}
		return err
	})
	if err != nil {
		c.cleanup()
	}
	return err == nil, err
}

func (c *scheduledLocal) cleanup() {
	if c.temp != "" {
		removeArchiveTemp(c.temp)
		c.temp = ""
	}
}
