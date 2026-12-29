package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

var rotationProcRoot = "/proc"

type logInode struct{ dev, ino uint64 }

func inodeOf(info os.FileInfo) logInode {
	st := info.Sys().(*syscall.Stat_t)
	return logInode{uint64(st.Dev), uint64(st.Ino)}
}

// Sending USR1 is asynchronous. Match inodes, not host paths, since the
// container and agent can see different mount points for the same log.
func waitForLogRelease(ctx context.Context, pending []logRotation, pids []string) (map[int]bool, error) {
	targets := make(map[logInode]int)
	for i, r := range pending {
		for _, path := range r.files {
			info, err := regularLog(path)
			if err != nil {
				return nil, err
			}
			targets[inodeOf(info)] = i
		}
	}
	for delay := 100 * time.Millisecond; ; delay = min(2*delay, time.Second) {
		busy := map[int]bool{}
		visible := false
		for _, pid := range pids {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			dir := filepath.Join(rotationProcRoot, pid, "fd")
			fds, err := os.ReadDir(dir)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			visible = true
			for _, fd := range fds {
				path := filepath.Join(dir, fd.Name())
				target, err := os.Readlink(path)
				if os.IsNotExist(err) {
					continue
				}
				if err != nil {
					return nil, err
				}
				if !strings.HasSuffix(target, "/access.log") && !strings.HasSuffix(target, "/error.log") {
					continue
				}
				info, err := os.Stat(path)
				if os.IsNotExist(err) {
					continue
				}
				if err != nil {
					return nil, err
				}
				if i, ok := targets[inodeOf(info)]; ok {
					data, err := os.ReadFile(filepath.Join(rotationProcRoot, pid, "fdinfo", fd.Name()))
					if os.IsNotExist(err) {
						continue
					}
					if err != nil {
						return nil, err
					}
					_, tail, ok := strings.Cut(string(data), "flags:")
					if !ok {
						return nil, errors.New("missing OpenResty descriptor flags")
					}
					flags, err := strconv.ParseUint(strings.TrimSpace(strings.SplitN(tail, "\n", 2)[0]), 8, 64)
					if err != nil {
						return nil, err
					}
					if flags&unix.O_ACCMODE != unix.O_RDONLY {
						busy[i] = true
					}
				}
			}
		}
		if len(pids) > 0 && !visible {
			return nil, errors.New("OpenResty PIDs unavailable in host /proc")
		}
		if len(busy) == 0 {
			return busy, nil
		}
		select {
		case <-ctx.Done():
			return busy, nil
		case <-time.After(delay):
		}
	}
}
