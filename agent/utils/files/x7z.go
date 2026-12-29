package files

import (
	"context"

	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
)

type X7zArchiver struct {
}

func NewX7zArchiver() ShellArchiver {
	return &X7zArchiver{}
}

func (z X7zArchiver) Extract(ctx context.Context, filePath, dstDir string, _ string) error {
	if err := checkCmdAvailability("7z"); err != nil {
		return err
	}
	return cmd.NewCommandMgr(cmd.WithContext(ctx)).Run("7z", "x", "-y", "-o"+dstDir, filePath)
}

func (z X7zArchiver) Compress(ctx context.Context, sourcePaths []string, dstFile string, _ string) error {
	return compressEntries(ctx, X7z, sourcePaths, dstFile, true)
}
