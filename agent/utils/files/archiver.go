package files

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
)

type ShellArchiver interface {
	Extract(ctx context.Context, filePath, dstDir string, secret string) error
	Compress(ctx context.Context, sourcePaths []string, dstFile string, secret string) error
}

func NewShellArchiver(compressType CompressType) (ShellArchiver, error) {
	return shellArchiver(compressType, false)
}

func NewExtractShellArchiver(compressType CompressType) (ShellArchiver, error) {
	return shellArchiver(compressType, true)
}

func shellArchiver(kind CompressType, extract bool) (ShellArchiver, error) {
	var archiver ShellArchiver
	command := string(kind)
	switch kind {
	case Tar, Gz, Bz2, TarBz2, Tgz, Xz, TarXz:
		command, archiver = "tar", NewTarArchiver(kind)
	case TarGz:
		command, archiver = "tar", NewTarGzArchiver()
	case Zip:
		archiver = NewZipArchiver()
		if extract {
			command = "unzip"
		}
	case Rar:
		archiver = NewRarArchiver()
		if extract {
			command = "unrar"
		}
	case X7z:
		archiver = NewX7zArchiver()
	default:
		return nil, buserr.New("unsupported compress type")
	}
	if err := checkCmdAvailability(command); err != nil {
		return nil, err
	}
	return archiver, nil
}

func checkCmdAvailability(cmdStr string) error {
	if cmd.Which(cmdStr) {
		return nil
	}
	return buserr.WithName("ErrCmdNotFound", cmdStr)
}

// ZIP, RAR and 7z take a single working directory and a list of entries.
func compressEntries(ctx context.Context, kind CompressType, paths []string, dst string, preserveLinks bool) error {
	if len(paths) == 0 {
		return fmt.Errorf("no files to archive")
	}
	name := string(kind)
	if err := checkCmdAvailability(name); err != nil {
		return err
	}
	var options []string
	switch kind {
	case Zip:
		options = []string{"-qr"}
		if preserveLinks {
			options = append(options, "-y")
		}
	case Rar:
		options = []string{"a", "-r", "-oh", "-ol", "-ow"}
	case X7z:
		options = []string{"a", "-snh", "-snl", "-spd"}
	default:
		return fmt.Errorf("unsupported archive format %q", kind)
	}
	dst, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	base := filepath.Dir(paths[0])
	return atomicArchive(ctx, kind, dst, func(output string) error {
		args := append(options, output)
		for _, src := range paths {
			if filepath.Dir(src) != base {
				return fmt.Errorf("archive entries must share a directory")
			}
			args = append(args, archiveOperand(filepath.Base(src)))
		}
		return cmd.NewCommandMgr(cmd.WithWorkDir(base), cmd.WithContext(ctx)).Run(name, args...)
	})
}
