package files

import (
	"context"
	"fmt"
	"math"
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

func (f FileOp) BackupCompress(src, dst, secret, exclusions string) error {
	return f.BackupCompressWithContext(context.Background(), src, dst, secret, exclusions)
}

func (f FileOp) BackupCompressWithContext(ctx context.Context, src, dst, secret, exclusions string) error {
	return BackupArchive(ctx, []string{src}, dst, secret, exclusions)
}

func (f FileOp) BackupCompressFiles(paths []string, dst, secret string) error {
	return f.BackupCompressFilesWithContext(context.Background(), paths, dst, secret)
}

func (f FileOp) BackupCompressFilesWithContext(ctx context.Context, paths []string, dst, secret string) error {
	return BackupArchive(ctx, paths, dst, secret, "")
}

func tarExclusions(src, rules string) ([]string, error) {
	var args []string
	seen := make(map[string]bool)
	for _, rule := range strings.Split(rules, ",") {
		if rule == "" {
			continue
		}
		if filepath.IsAbs(rule) {
			rel, err := filepath.Rel(src, rule)
			if err != nil {
				return nil, err
			}
			rule = rel
		}
		if !seen[rule] {
			args = append(args, "--exclude", rule)
			seen[rule] = true
		}
	}
	return args, nil
}

// All supported formats store the selected entries by basename.
func validateArchiveNames(paths []string) error {
	seen := make(map[string]string, len(paths))
	for _, src := range paths {
		name := filepath.Base(src)
		if prev, ok := seen[name]; ok {
			return fmt.Errorf("duplicate backup entry %q from %q and %q", name, prev, src)
		}
		seen[name] = src
	}
	return nil
}

type archiveInputs struct {
	args      []string
	sameDir   bool
	fileBytes uint64
}

func backupSources(ctx context.Context, paths []string, dst string, excludes []string) (archiveInputs, error) {
	inputs := archiveInputs{sameDir: true}
	if err := validateArchiveNames(paths); err != nil {
		return inputs, err
	}
	if len(paths) == 0 {
		return inputs, fmt.Errorf("backup source paths cannot be empty")
	}
	dst, err := filepath.Abs(dst)
	if err != nil {
		return inputs, err
	}
	out, err := filepath.EvalSymlinks(filepath.Dir(dst))
	if err != nil {
		return inputs, err
	}
	var firstDir string
	for _, src := range paths {
		if ctx != nil && ctx.Err() != nil {
			return inputs, ctx.Err()
		}
		if src == "" {
			return inputs, fmt.Errorf("empty backup source")
		}
		src, err := filepath.Abs(src)
		if err != nil {
			return inputs, err
		}
		info, err := os.Lstat(src)
		if err != nil {
			return inputs, err
		}
		if src == dst {
			return inputs, fmt.Errorf("backup destination equals source %q", src)
		}
		if info.IsDir() {
			dir, err := filepath.EvalSymlinks(src)
			if err != nil {
				return inputs, err
			}
			rel, err := filepath.Rel(dir, out)
			if err != nil {
				return inputs, err
			}
			if filepath.IsLocal(rel) && !excludedOutput(rel, excludes) {
				return inputs, fmt.Errorf("backup destination %q is inside source %q", dst, src)
			}
		}
		if info.Mode().IsRegular() {
			if size := uint64(info.Size()); size > math.MaxUint64-inputs.fileBytes {
				inputs.fileBytes = math.MaxUint64
			} else {
				inputs.fileBytes += size
			}
		}
		dir := filepath.Dir(src)
		if firstDir == "" {
			firstDir = dir
		} else if dir != firstDir {
			inputs.sameDir = false
		}
		// A global "--" would disable subsequent -C options.
		inputs.args = append(inputs.args, "-C", dir, archiveOperand(filepath.Base(src)))
	}
	return inputs, nil
}

// Only accept an explicitly excluded directory ancestor. A wildcard that
// matches the archive name alone cannot protect the temporary output tree.
func excludedOutput(rel string, excludes []string) bool {
	for i := 1; i < len(excludes); i += 2 {
		rule := excludes[i]
		if rule == "." || !filepath.IsLocal(rule) || strings.ContainsAny(rule, "*?[]\\") {
			continue
		}
		if rel == rule || strings.HasPrefix(rel, rule+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func archiveOperand(name string) string {
	if strings.HasPrefix(name, "-") || strings.HasPrefix(name, "@") {
		return "./" + name
	}
	return name
}

// CheckBackupCommands checks the external tools needed by a scheduled archive.
func CheckBackupCommands(format, secret string) error {
	if err := ValidateBackupFormat(format, secret); err != nil {
		return err
	}
	kind := CompressType(NormalizeBackupFormat(format))
	var commands []string
	switch kind {
	case Zip, Rar, X7z:
		commands = []string{string(kind)}
	case TarGz, Tgz, Gz:
		commands = []string{"tar", "gzip"}
	case TarXz, Xz:
		commands = []string{"tar", "xz"}
	case TarBz2, Bz2:
		commands = []string{"tar", "bzip2"}
	default:
		commands = []string{"tar"}
	}
	if secret != "" {
		commands = append(commands, "openssl")
	}
	for _, name := range commands {
		if err := checkCmdAvailability(name); err != nil {
			return err
		}
	}
	return nil
}

func BackupArchive(ctx context.Context, sources []string, dst, secret, exclusions string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	format := BackupArchiveFormat(dst)
	if format == "" {
		return fmt.Errorf("unsupported backup archive: %s", dst)
	}
	if err := ValidateBackupFormat(format, secret); err != nil {
		return err
	}
	dst, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	dir := filepath.Dir(dst)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	var excludes []string
	if exclusions != "" {
		if len(sources) != 1 {
			return fmt.Errorf("exclusions require one backup source")
		}
		src, err := filepath.Abs(sources[0])
		if err != nil {
			return err
		}
		excludes, err = tarExclusions(src, exclusions)
		if err != nil {
			return err
		}
	}
	inputs, err := backupSources(ctx, sources, dst, excludes)
	if err != nil {
		return err
	}
	args := append(excludes, inputs.args...)
	kind := CompressType(format)
	switch kind {
	case Zip, Rar, X7z:
		if inputs.sameDir && len(excludes) == 0 {
			return compressEntries(ctx, kind, sources, dst, true)
		}
		if len(excludes) == 0 {
			if err := checkBackupInput(ctx, dir, inputs.fileBytes); err != nil {
				return err
			}
		}
		return compressStagedEntries(ctx, kind, dst, args)
	}
	return writeTar(ctx, kind, dst, secret, args, cmd.WithIgnoreExist1())
}

// Non-tar tools require a common parent directory and cannot apply tar exclusions.
func compressStagedEntries(ctx context.Context, kind CompressType, dst string, args []string) error {
	if err := checkCmdAvailability("tar"); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dst), ".backup-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	_, err = cmd.NewCommandMgr(cmd.WithContext(ctx)).RunPipe(
		cmd.PipeCommand{Name: "tar", Args: append([]string{"-cf", "-"}, args...), IgnoreExit1: true},
		cmd.PipeCommand{Name: "tar", Args: []string{"-xf", "-", "-C", stage}},
	)
	if err = checkBackupOutput(ctx, stage, err); err != nil {
		return err
	}
	entries, err := os.ReadDir(stage)
	if err != nil {
		return err
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		paths = append(paths, filepath.Join(stage, entry.Name()))
	}
	if len(paths) == 0 {
		return fmt.Errorf("no files remain after applying backup exclusions")
	}
	return compressEntries(ctx, kind, paths, dst, true)
}

func atomicArchive(ctx context.Context, kind CompressType, dst string, write func(string) error) error {
	temp, err := os.MkdirTemp(filepath.Dir(dst), ".backup-output-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	output := filepath.Join(temp, "archive."+string(kind))
	if err = checkBackupOutput(ctx, temp, write(output)); err != nil {
		return err
	}
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	info, err := os.Stat(output)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return fmt.Errorf("empty or invalid archive: %s", dst)
	}
	return os.Rename(output, dst)
}
