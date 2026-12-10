package files

import "golang.org/x/sys/unix"

const shareDirFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC

func openShareFileFD(abs string) (int, error) {
	return walkShareFilePath(abs)
}
