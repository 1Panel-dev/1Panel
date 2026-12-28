package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/i18n"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

var websiteRotationMu sync.Mutex

type logRotation struct {
	site      model.Website
	stage     string
	files     []string
	name      string
	record    *model.BackupRecord
	stageInfo os.FileInfo
}

func (u *CronjobService) rotateWebsiteLogs(t *task.Task, job model.Cronjob, sites []model.Website, start time.Time, clients map[string]backupClientHelper) error {
	if !websiteRotationMu.TryLock() {
		return errors.New("website log rotation already running")
	}
	defer websiteRotationMu.Unlock()
	if len(sites) == 0 {
		return nil
	}
	if err := files.CheckBackupCommands(job.CompressType, job.Secret); err != nil {
		return err
	}
	ctx := t.TaskCtx
	if ctx == nil {
		ctx = context.Background()
	}
	if job.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(job.Timeout)*time.Second)
		defer cancel()
	}
	install, err := getAppInstallByKey(constant.AppOpenresty)
	if err != nil {
		return err
	}
	container := install.ContainerName
	if container == "" {
		return errors.New("missing OpenResty container name")
	}
	status, err := cmd.NewCommandMgr(cmd.WithContext(ctx), cmd.WithTimeout(20*time.Second)).RunWithStdout("docker", "inspect", "--type", "container", "--format", "{{.State.Status}}", container)
	if err != nil {
		return err
	}
	status = strings.TrimSpace(status)
	switch status {
	case "running", "exited", "created":
	default:
		return fmt.Errorf("cannot rotate OpenResty logs in container state %q", status)
	}
	var failures []error
	failed := make(map[string]bool)
	report := func(site model.Website, err error) {
		failed[site.Alias] = true
		err = fmt.Errorf("%s: %w", site.Alias, err)
		t.LogFailedWithErr("CutWebsiteLog", err)
		failures = append(failures, err)
	}
	var pending []logRotation
	needsReopen := false
	for _, site := range sites {
		if ctx.Err() != nil {
			break
		}
		rotations, err := prepareSiteLogs(ctx, t, site, job, start)
		for _, rotation := range rotations {
			needsReopen = needsReopen || rotation.stage != ""
			if len(rotation.files) > 0 {
				pending = append(pending, rotation)
			}
		}
		if err != nil {
			report(site, err)
		}
	}
	// Even a partially prepared site may have moved one live log. Signal once
	// before leaving the batch, including when cancellation interrupted preparation.
	var pids []string
	if needsReopen && status == "running" {
		if err := opNginxContext(context.WithoutCancel(ctx), container, constant.NginxReopen); err != nil {
			return errors.Join(append(failures, fmt.Errorf("OpenResty reopen failed, retained pending logs: %w", err))...)
		}
		// docker top returns host PIDs. Do not poll every process on the node.
		out, err := cmd.NewCommandMgr(cmd.WithContext(ctx), cmd.WithTimeout(10*time.Second)).RunWithStdout("docker", "top", container, "-eo", "pid")
		if err != nil {
			return err
		}
		for _, pid := range strings.Fields(out) {
			if n, err := strconv.Atoi(pid); err == nil && n > 0 {
				pids = append(pids, pid)
			}
		}
		if len(pids) == 0 {
			return errors.New("no OpenResty processes visible, retained pending logs")
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(pending) == 0 {
		return errors.Join(failures...)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	busy, err := waitForLogRelease(waitCtx, pending, pids)
	cancel()
	if err != nil {
		return errors.Join(append(failures, err)...)
	}
	completed := make(map[string]*model.BackupRecord)
	for i := range pending {
		rotation := &pending[i]
		if err := ctx.Err(); err != nil {
			return err
		}
		if busy[i] {
			report(rotation.site, errors.New("old logs still open, retained for next rotation"))
			continue
		}
		if err := rotation.archive(ctx, t, job); err != nil {
			report(rotation.site, err)
			continue
		}
		completed[rotation.site.Alias] = rotation.record
	}
	// Pruning before every stage is verified can destroy the only evidence
	// that a partially cleaned log was already archived.
	for alias, record := range completed {
		if !failed[alias] && job.RetainCopies > 0 {
			u.removeExpiredBackup(job, clients, *record)
		}
	}
	return errors.Join(failures...)
}

func regularLog(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, fmt.Errorf("unsafe log file %q", path)
	}
	return info, nil
}

// Recover only this job's directories. A different job may use a different
// password or storage policy, so report its leftovers without adopting them.
func prepareSiteLogs(ctx context.Context, t *task.Task, site model.Website, job model.Cronjob, start time.Time) ([]logRotation, error) {
	if !filepath.IsLocal(site.Alias) || site.Alias == "." || filepath.Base(site.Alias) != site.Alias || filepath.Base(site.PrimaryDomain) != site.PrimaryDomain {
		return nil, errors.New("invalid website log path")
	}
	dir := filepath.Join(GetSiteDir(site.Alias), "log")
	root, err := openLogRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	prefix := fmt.Sprintf(".1panel-rotate-%d-", job.ID)
	var rotations []logRotation
	var failures []error
	partial := false
	prepare := func(stage, name string, protected bool) {
		r := logRotation{site: site, stage: filepath.Join(dir, stage), name: name}
		if err := r.prepare(root, job, prefix, protected); err != nil {
			failures = append(failures, err)
			// Isolate complete or committed stages. Only an unfinished rename
			// still needs a live log to finish this rotation.
			if r.record == nil || r.record.ID == 0 {
				for _, file := range []string{"access.log", "error.log"} {
					if _, err := regularLog(filepath.Join(r.stage, file)); err != nil {
						partial = true
						break
					}
				}
			}
			r.files = nil
		}
		rotations = append(rotations, r)
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return rotations, err
		}
		id, ok := strings.CutPrefix(e.Name(), prefix)
		if !ok {
			if strings.HasPrefix(e.Name(), ".1panel-rotate-") {
				t.Logf("Pending logs from another job retained: %s", filepath.Join(dir, e.Name()))
			}
			continue
		}
		var name string
		protected := strings.HasPrefix(id, "enc-")
		switch {
		case protected:
			name = strings.TrimPrefix(id, "enc-")
		case strings.HasPrefix(id, "plain-"):
			name = strings.TrimPrefix(id, "plain-")
		default:
			// Legacy stages used just a timestamp and optionally the format.
			format := files.BackupArchiveFormat(id)
			protected = format == "tar.gz"
			name = site.PrimaryDomain + "_log_" + id
			if format == "" {
				name = backupArchiveName(name, job.CompressType)
			}
		}
		prepare(e.Name(), name, protected)
	}
	// Finish partial renames first, then include data written since the failure.
	if partial {
		return rotations, errors.Join(failures...)
	}
	fresh := len(rotations) == 0
	for _, name := range []string{"access.log", "error.log"} {
		info, err := regularLog(filepath.Join(dir, name))
		if err != nil {
			return rotations, err
		}
		fresh = fresh || info.Size() > 0
	}
	if fresh && ctx.Err() == nil {
		name := backupArchiveName(archiveLabel(site.PrimaryDomain)+"_log_"+start.Format(constant.DateTimeSlimLayout)+"_"+uuid.NewString()[:12], job.CompressType)
		stage := rotationStage(prefix, name, job.Secret)
		if err := root.Mkdir(stage, 0700); err != nil {
			return rotations, err
		}
		prepare(stage, name, job.Secret != "")
	}
	return rotations, errors.Join(failures...)
}

func rotationStage(prefix, name, secret string) string {
	if secret != "" {
		return prefix + "enc-" + name
	}
	return prefix + "plain-" + name
}

// Pin the directory and confine rename/unlink operations to it.
func openLogRoot(dir string) (*os.Root, error) {
	site, err := os.Lstat(filepath.Dir(dir))
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !site.IsDir() || !info.IsDir() {
		return nil, fmt.Errorf("unsafe website log path %q", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	current, err := root.Stat(".")
	if err != nil || !os.SameFile(info, current) {
		root.Close()
		return nil, fmt.Errorf("log directory changed: %s", dir)
	}
	return root, nil
}

func (r *logRotation) prepare(root *os.Root, job model.Cronjob, prefix string, protected bool) error {
	stage := filepath.Base(r.stage)
	info, err := root.Lstat(stage)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return fmt.Errorf("unsafe pending directory %q", stage)
	}
	r.stageInfo = info
	r.record, err = backupRepo.GetRecord(backupRepo.WithByCronID(job.ID), backupRepo.WithByFileName(r.name))
	if err != nil {
		return err
	}
	if r.record.ID == 0 {
		if protected && job.Secret == "" {
			return fmt.Errorf("pending logs require a tar.gz password: %s", stage)
		}
		nextName := backupArchiveName(r.name, job.CompressType)
		if nextName != r.name {
			// A format change must not replace an existing archive.
			dst := filepath.Join(global.Dir.LocalBackupDir, "log", "website", r.site.Alias, nextName)
			if _, err := os.Lstat(dst); !os.IsNotExist(err) {
				return fmt.Errorf("cannot switch pending archive to %s", dst)
			}
			r.name = nextName
		}
		next := rotationStage(prefix, r.name, job.Secret)
		if stage != next {
			if _, err := root.Lstat(next); !os.IsNotExist(err) {
				return fmt.Errorf("cannot use pending directory %q: destination unavailable", next)
			}
			if err := root.Rename(stage, next); err != nil {
				return err
			}
			stage, r.stage = next, filepath.Join(root.Name(), next)
		}
	}
	for _, name := range []string{"access.log", "error.log"} {
		old := filepath.Join(stage, name)
		info, err := root.Lstat(old)
		if os.IsNotExist(err) {
			// A committed record means cleanup was interrupted. Never take the new live log.
			if r.record.ID != 0 {
				continue
			}
			if _, err := regularLog(filepath.Join(root.Name(), name)); err != nil {
				return err
			}
			if err := root.Rename(name, old); err != nil {
				return err
			}
			info, err = root.Lstat(old)
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 {
			return fmt.Errorf("unsafe rotated log %s", old)
		}
		if r.record.ID == 0 {
			if _, err := regularLog(filepath.Join(root.Name(), name)); os.IsNotExist(err) {
				f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if err != nil {
					return err
				}
				st := info.Sys().(*syscall.Stat_t)
				err = f.Chown(int(st.Uid), int(st.Gid))
				if err == nil {
					err = f.Chmod(info.Mode().Perm())
				}
				f.Close()
				if err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		}
		r.files = append(r.files, filepath.Join(r.stage, name))
	}
	if len(r.files) == 0 {
		return r.cleanup(nil)
	}
	return nil
}

func (r logRotation) cleanup(originals []os.FileInfo) error {
	root, err := openLogRoot(filepath.Dir(r.stage))
	if err != nil {
		return err
	}
	defer root.Close()
	stage := filepath.Base(r.stage)
	info, err := root.Lstat(stage)
	if err != nil || !os.SameFile(info, r.stageInfo) {
		return fmt.Errorf("pending directory changed: %s", stage)
	}
	pending, err := root.OpenRoot(stage)
	if err != nil {
		return err
	}
	defer pending.Close()
	if info, err := pending.Stat("."); err != nil || !os.SameFile(info, r.stageInfo) {
		return fmt.Errorf("pending directory changed: %s", stage)
	}
	for i, file := range r.files {
		info, err := pending.Lstat(filepath.Base(file))
		if err != nil || !sameLog(originals[i], info) {
			return fmt.Errorf("rotated log changed before cleanup: %s", file)
		}
		if err := pending.Remove(filepath.Base(file)); err != nil {
			return err
		}
	}
	return root.Remove(stage)
}

func (r *logRotation) archive(ctx context.Context, t *task.Task, job model.Cronjob) error {
	dir := filepath.Join("log", "website", r.site.Alias)
	dst := filepath.Join(global.Dir.LocalBackupDir, dir, r.name)
	record := r.record
	proof := rotationProof{Logs: make(map[string]string)}
	if record.ID != 0 {
		if record.Status != constant.StatusSuccess || record.Type != "cut-website-log" || record.FileDir != dir || json.Unmarshal([]byte(record.Args), &proof) != nil {
			return fmt.Errorf("cannot verify recorded archive %s, retained pending logs", dst)
		}
	}
	originals := make([]os.FileInfo, len(r.files))
	for i, path := range r.files {
		info, err := regularLog(path)
		if err != nil {
			return err
		}
		originals[i] = info
		sum, err := rotationDigest(ctx, path, info)
		if err != nil {
			return err
		}
		name := filepath.Base(path)
		if record.ID != 0 && proof.Logs[name] != sum {
			return fmt.Errorf("pending log differs from recorded backup: %s", path)
		}
		proof.Logs[name] = sum
	}
	if record.ID == 0 {
		if err := r.compress(ctx, t, job, dst, originals); err != nil {
			return err
		}
		record = &model.BackupRecord{
			Status: constant.StatusSuccess, From: "cronjob", Type: "cut-website-log",
			CronjobID: job.ID, Name: r.site.Alias, DetailName: r.site.Alias,
			DownloadAccountID: job.DownloadAccountID, SourceAccountIDs: job.SourceAccountIDs,
			FileDir: dir, FileName: r.name,
		}
	}
	info, err := regularLog(dst)
	if err != nil || info.Size() == 0 {
		return fmt.Errorf("missing or invalid archive %s", dst)
	}
	sum, err := rotationDigest(ctx, dst, info)
	if err != nil {
		return err
	}
	if record.ID == 0 {
		proof.Archive = sum
		data, err := json.Marshal(proof)
		if err != nil {
			return err
		}
		record.Args = string(data)
		if err := backupRepo.CreateRecord(record); err != nil {
			return err
		}
	} else if proof.Archive != sum {
		return fmt.Errorf("cannot verify recorded archive %s, retained pending logs", dst)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := r.cleanup(originals); err != nil {
		return err
	}
	r.record = record
	t.Log(i18n.GetMsgWithMap("CutWebsiteLogSuccess", map[string]interface{}{"name": r.site.PrimaryDomain, "path": dst}))
	return nil
}

func (r logRotation) compress(ctx context.Context, t *task.Task, job model.Cronjob, dst string, originals []os.FileInfo) error {
	// Unlike a directory backup, rotation deletes the input. Treat every
	// nonzero compressor exit as a failure, including tar exit 1.
	archiver, err := files.NewShellArchiver(files.CompressType(files.BackupArchiveFormat(r.name)))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return err
	}
	for attempt := uint(0); ; attempt++ {
		err = archiver.Compress(ctx, r.files, dst, job.Secret)
		if err == nil {
			break
		}
		if attempt >= job.RetryTimes {
			return err
		}
		t.Logf("%s: %v", r.site.Alias, err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	for i, path := range r.files {
		before := originals[i]
		after, err := regularLog(path)
		if err != nil || !sameLog(before, after) {
			_ = os.Remove(dst)
			return fmt.Errorf("rotated log changed while archiving: %s", path)
		}
	}
	return nil
}

// A delayed retry must not become newer than logs rotated during the outage.
func rotationTime(record model.BackupRecord) string {
	const marker = "_log_"
	if i := strings.LastIndex(record.FileName, marker); i >= 0 {
		s := record.FileName[i+len(marker):]
		if len(s) >= len(constant.DateTimeSlimLayout) {
			stamp := s[:len(constant.DateTimeSlimLayout)]
			if _, err := time.Parse(constant.DateTimeSlimLayout, stamp); err == nil {
				return stamp
			}
		}
	}
	return record.CreatedAt.Format(constant.DateTimeSlimLayout)
}

type rotationProof struct {
	Archive string            `json:"archive"`
	Logs    map[string]string `json:"logs"`
}

func sameLog(before, after os.FileInfo) bool {
	return os.SameFile(before, after) && before.Size() == after.Size() && before.ModTime().Equal(after.ModTime()) && after.Sys().(*syscall.Stat_t).Nlink == 1
}

func rotationDigest(ctx context.Context, path string, expected os.FileInfo) (string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !sameLog(expected, info) {
		return "", fmt.Errorf("file changed: %s", path)
	}
	h := sha256.New()
	if _, err := io.CopyN(h, files.NewContextReader(ctx, f), info.Size()); err != nil {
		return "", err
	}
	after, err := regularLog(path)
	if err != nil || !sameLog(info, after) {
		return "", fmt.Errorf("file changed while verifying: %s", path)
	}
	return fmt.Sprintf("%d:%x", info.Size(), h.Sum(nil)), nil
}
