package files

import "golang.org/x/sys/unix"

const shareDirFlags = unix.O_PATH | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC

func openShareFileFD(abs string) (int, error) {
	how := unix.OpenHow{
		Flags:   shareFileFlags | unix.O_LARGEFILE,
		Resolve: unix.RESOLVE_NO_SYMLINKS,
	}
	fd, err := unix.Openat2(unix.AT_FDCWD, abs, &how)
	if err == unix.ENOSYS {
		return walkShareFilePath(abs)
	}
	return fd, err
}
