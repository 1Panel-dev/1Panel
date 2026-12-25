package files

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
)

var backupFormats = []string{"tar.bz2", "tar.gz", "tar.xz", "zip", "gz", "bz2", "tar", "tgz", "xz", "rar", "7z"}

func NormalizeBackupFormat(format string) string {
	if format == "" {
		return "tar.gz"
	}
	return format
}

func ValidateBackupFormat(format, secret string) error {
	format = NormalizeBackupFormat(format)
	for _, supported := range backupFormats {
		if format == supported {
			if secret != "" && format != "tar.gz" {
				return fmt.Errorf("only tar.gz backups support a password")
			}
			return nil
		}
	}
	return fmt.Errorf("unsupported backup compression format: %s", format)
}

func BackupArchiveFormat(name string) string {
	for _, format := range backupFormats {
		if strings.HasSuffix(name, "."+format) {
			return format
		}
	}
	return ""
}

func BackupArchiveStem(name string) string {
	format := BackupArchiveFormat(name)
	if format == "" {
		return name
	}
	return strings.TrimSuffix(name, "."+format)
}

// BackupCompress includes the source entry itself and preserves backup exclusion semantics.
func (f FileOp) BackupCompress(src, dst, secret, exclusions string) error {
	return f.BackupCompressWithContext(context.Background(), src, dst, secret, exclusions)
}

func (f FileOp) BackupCompressWithContext(ctx context.Context, src, dst, secret, exclusions string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := os.Lstat(src); err != nil {
		return err
	}

	base, item := filepath.Dir(src), filepath.Base(src)
	args := []string{}
	for _, exclude := range strings.Split(exclusions, ",") {
		if exclude == "" {
			continue
		}
		if filepath.IsAbs(exclude) {
			var err error
			exclude, err = filepath.Rel(src, exclude)
			if err != nil {
				return err
			}
		}
		args = append(args, "--exclude", exclude)
	}
	args = append(args, "-C", base, item)
	var directPaths []string
	if exclusions == "" {
		directPaths = []string{src}
	}
	return compressBackupArchive(ctx, dst, secret, args, directPaths)
}

func (f FileOp) BackupCompressFiles(paths []string, dst, secret string) error {
	return f.BackupCompressFilesWithContext(context.Background(), paths, dst, secret)
}

func (f FileOp) BackupCompressFilesWithContext(ctx context.Context, paths []string, dst, secret string) error {
	if len(paths) == 0 {
		return fmt.Errorf("backup source paths cannot be empty")
	}
	args := []string{}
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := os.Lstat(p); err != nil {
			return err
		}
		args = append(args, "-C", filepath.Dir(p), filepath.Base(p))
	}
	directPaths := paths
	for _, p := range paths[1:] {
		if filepath.Dir(p) != filepath.Dir(paths[0]) {
			directPaths = nil
			break
		}
	}
	return compressBackupArchive(ctx, dst, secret, args, directPaths)
}

// Tar handles exclusions and arbitrary source directories directly. Other formats
// use the source paths when possible, otherwise stage the filtered archive tree.
func compressBackupArchive(ctx context.Context, dst, secret string, tarArgs, directPaths []string) error {
	format := BackupArchiveFormat(dst)
	if format == "" {
		return fmt.Errorf("unsupported backup archive: %s", dst)
	}
	if err := ValidateBackupFormat(format, secret); err != nil {
		return err
	}
	archiver, err := NewShellArchiver(CompressType(format))
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	mgr := cmd.NewCommandMgr(cmd.WithContext(ctx))
	if format == "tar.gz" {
		return atomicBackupArchive(ctx, dst, func(output string) error {
			if secret != "" {
				return runTarGzEncryptToFile(mgr, output, secret, tarArgs...)
			}
			return runTarGzToFile(mgr, output, tarArgs...)
		})
	}
	// Tar variants support the existing exclusions and multi-directory arguments directly.
	if tarArchiver, ok := archiver.(*TarArchiver); ok {
		return atomicBackupArchive(ctx, dst, func(output string) error {
			args := append([]string{tarArchiver.getOptionStr("compress"), output}, tarArgs...)
			return mgr.Run("tar", args...)
		})
	}
	if zipArchiver, ok := archiver.(*ZipArchiver); ok {
		zipArchiver.PreserveLinks = true
	}
	if len(directPaths) > 0 {
		return atomicBackupArchive(ctx, dst, func(output string) error {
			return archiver.Compress(ctx, directPaths, output, "")
		})
	}
	stage, err := os.MkdirTemp(filepath.Dir(dst), ".backup-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	payload := filepath.Join(stage, "payload")
	if err = os.Mkdir(payload, 0700); err != nil {
		return err
	}
	if _, err = mgr.RunPipe(
		cmd.PipeCommand{Name: "tar", Args: append([]string{"-cf", "-"}, tarArgs...)},
		cmd.PipeCommand{Name: "tar", Args: []string{"-xf", "-", "-C", payload}},
	); err != nil {
		return err
	}
	entries, err := os.ReadDir(payload)
	if err != nil {
		return err
	}
	paths := []string{}
	for _, entry := range entries {
		paths = append(paths, filepath.Join(payload, entry.Name()))
	}
	if len(paths) == 0 {
		return fmt.Errorf("no files remain after applying backup exclusions")
	}
	output := filepath.Join(stage, "archive."+format)
	if err = archiver.Compress(ctx, paths, output, ""); err != nil {
		return err
	}
	return publishBackupArchive(ctx, output, dst)
}

func atomicBackupArchive(ctx context.Context, dst string, write func(string) error) error {
	temp, err := os.MkdirTemp(filepath.Dir(dst), ".backup-output-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	output := filepath.Join(temp, filepath.Base(dst))
	if err = write(output); err != nil {
		return err
	}
	return publishBackupArchive(ctx, output, dst)
}

func publishBackupArchive(ctx context.Context, output, dst string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(output, dst)
}
