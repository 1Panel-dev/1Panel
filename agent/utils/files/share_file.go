package files

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/buserr"
	"golang.org/x/sys/unix"
)

const shareFileFlags = unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_NOCTTY | unix.O_CLOEXEC

func ResolveShareFileTarget(path string) (string, error) {
	abs, err := shareFileAbsolutePath(path)
	if err != nil {
		return "", err
	}
	if isSensitiveSSHPath(abs) {
		return "", buserr.New("ErrSensitiveFileRead")
	}
	target, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", buserr.New("ErrFileSharePath")
	}
	if isSensitiveSSHPath(target) {
		return "", buserr.New("ErrSensitiveFileRead")
	}
	if target == abs {
		return "", nil
	}
	return target, nil
}

func OpenShareFile(path string) (*os.File, os.FileInfo, error) {
	abs, err := shareFileAbsolutePath(path)
	if err != nil {
		return nil, nil, err
	}
	if ShouldDenySensitiveFileRead(abs) {
		return nil, nil, buserr.New("ErrSensitiveFileRead")
	}
	fd, err := openShareFileFD(abs)
	if err != nil {
		return nil, nil, buserr.New("ErrFileSharePath")
	}
	file := os.NewFile(uintptr(fd), abs)
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, nil, buserr.New("ErrFileSharePath")
	}
	return file, info, nil
}

func shareFileAbsolutePath(path string) (string, error) {
	if path == "" || strings.Contains("/"+path+"/", "/../") || strings.HasSuffix(path, "/") || filepath.Base(path) == "." {
		return "", buserr.New("ErrFileSharePath")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", buserr.New("ErrFileSharePath")
	}
	return abs, nil
}

func walkShareFilePath(abs string) (int, error) {
	components := strings.Split(strings.TrimPrefix(abs, "/"), "/")
	dir, err := unix.Open("/", shareDirFlags, 0)
	if err != nil {
		return -1, err
	}
	for _, component := range components[:len(components)-1] {
		next, err := unix.Openat(dir, component, shareDirFlags, 0)
		_ = unix.Close(dir)
		if err != nil {
			return -1, err
		}
		dir = next
	}
	defer unix.Close(dir)
	return unix.Openat(dir, components[len(components)-1], shareFileFlags, 0)
}
