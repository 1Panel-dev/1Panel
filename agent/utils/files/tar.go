package files

import (
	"context"
	"fmt"

	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
)

type TarArchiver struct {
	Cmd          string
	CompressType CompressType
}

func NewTarArchiver(compressType CompressType) ShellArchiver {
	return &TarArchiver{
		Cmd:          "tar",
		CompressType: compressType,
	}
}

func (t TarArchiver) Extract(ctx context.Context, FilePath string, dstDir string, secret string) error {
	return t.ExtractWithOptions(ctx, FilePath, dstDir, secret, false)
}

func (t TarArchiver) ExtractWithOptions(ctx context.Context, filePath, dstDir, _ string, preserveOwner bool) error {
	if err := checkCmdAvailability(t.Cmd); err != nil {
		return err
	}
	args := []string{t.getOptionStr("extract"), filePath, "-C", dstDir}
	if preserveOwner {
		args = append([]string{"--same-owner", "--same-permissions"}, args...)
	}
	return cmd.NewCommandMgr(cmd.WithContext(ctx)).Run(t.Cmd, args...)
}

func (t TarArchiver) Compress(ctx context.Context, sourcePaths []string, dstFile, secret string) error {
	inputs, err := backupSources(ctx, sourcePaths, dstFile, nil)
	if err != nil {
		return err
	}
	if t.CompressType != TarGz && secret != "" {
		return fmt.Errorf("only tar.gz archives support a password")
	}
	return writeTar(ctx, t.CompressType, dstFile, secret, inputs.args)
}

// Interactive compression stays strict. Only scheduled backups tolerate tar's
// changed-file exit status, and never apply that exception to OpenSSL.
func writeTar(ctx context.Context, kind CompressType, dst, secret string, args []string, opts ...cmd.Option) error {
	if err := checkCmdAvailability("tar"); err != nil {
		return err
	}
	return atomicArchive(ctx, kind, dst, func(output string) error {
		mgr := cmd.NewCommandMgr(append(opts, cmd.WithContext(ctx))...)
		if secret != "" {
			return runTarGzEncryptToFile(mgr, output, secret, args...)
		}
		option := TarArchiver{CompressType: kind}.getOptionStr("compress")
		return mgr.Run("tar", append([]string{option, output}, args...)...)
	})
}

func (t TarArchiver) getOptionStr(option string) string {
	switch t.CompressType {
	case Tar:
		if option == "compress" {
			return "-cf"
		}
		return "-xf"
	case Gz, Tgz, TarGz:
		if option == "compress" {
			return "-zcf"
		}
		return "-zxf"
	case Bz2, TarBz2:
		if option == "compress" {
			return "-jcf"
		}
		return "-jxf"
	case Xz, TarXz:
		if option == "compress" {
			return "-Jcf"
		}
		return "-Jxf"
	}
	return ""
}
