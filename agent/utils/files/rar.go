package files

import (
	"context"

	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
)

type RarArchiver struct {
}

func NewRarArchiver() ShellArchiver {
	return &RarArchiver{}
}

func (z RarArchiver) Extract(ctx context.Context, filePath, dstDir string, _ string) error {
	return z.ExtractWithOptions(ctx, filePath, dstDir, "", false)
}

func (z RarArchiver) ExtractWithOptions(ctx context.Context, filePath, dstDir, _ string, preserveOwner bool) error {
	if err := checkCmdAvailability("unrar"); err != nil {
		return err
	}
	args := []string{"x", "-y", "-o+"}
	if preserveOwner {
		args = append(args, "-oh", "-ol", "-ow")
	}
	args = append(args, filePath, dstDir)
	return cmd.NewCommandMgr(cmd.WithContext(ctx)).Run("unrar", args...)
}

func (z RarArchiver) Compress(ctx context.Context, sourcePaths []string, dstFile string, _ string) error {
	return compressEntries(ctx, Rar, sourcePaths, dstFile, true)
}
