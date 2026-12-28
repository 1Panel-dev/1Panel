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
	switch compressType {
	case Tar, Gz, Bz2, TarBz2, Tgz, Xz, TarXz:
		if err := checkCmdAvailability("tar"); err != nil {
			return nil, err
		}
		return NewTarArchiver(compressType), nil
	case TarGz:
		if err := checkCmdAvailability("tar"); err != nil {
			return nil, err
		}
		return NewTarGzArchiver(), nil
	case Zip:
		if err := checkCmdAvailability("zip"); err != nil {
			return nil, err
		}
		return NewZipArchiver(), nil
	case Rar:
		if err := checkCmdAvailability("rar"); err != nil {
			return nil, err
		}
		return NewRarArchiver(), nil
	case X7z:
		if err := checkCmdAvailability("7z"); err != nil {
			return nil, err
		}
		return NewX7zArchiver(), nil
	default:
		return nil, buserr.New("unsupported compress type")
	}
}

func NewExtractShellArchiver(compressType CompressType) (ShellArchiver, error) {
	switch compressType {
	case Tar, Gz, Bz2, TarBz2, Tgz, Xz, TarXz:
		if err := checkCmdAvailability("tar"); err != nil {
			return nil, err
		}
		return NewTarArchiver(compressType), nil
	case TarGz:
		if err := checkCmdAvailability("tar"); err != nil {
			return nil, err
		}
		return NewTarGzArchiver(), nil
	case Zip:
		if err := checkCmdAvailability("unzip"); err != nil {
			return nil, err
		}
		return NewZipArchiver(), nil
	case Rar:
		if err := checkCmdAvailability("unrar"); err != nil {
			return nil, err
		}
		return NewRarArchiver(), nil
	case X7z:
		if err := checkCmdAvailability("7z"); err != nil {
			return nil, err
		}
		return NewX7zArchiver(), nil
	default:
		return nil, buserr.New("unsupported decompress type")
	}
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
