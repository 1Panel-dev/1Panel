package service

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/clusterarchive"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

type ClusterBackupArtifact struct {
	ID            string                  `json:"id"`
	FileName      string                  `json:"fileName,omitempty"`
	Manifest      clusterarchive.Manifest `json:"manifest"`
	ArchiveFormat string                  `json:"archiveFormat"`
	Encrypted     bool                    `json:"encrypted"`
}

var clusterBackupLocks sync.Map

func clusterBackupRoot() string {
	return filepath.Join(global.Dir.LocalBackupDir, "application-ha")
}

func clusterBackupPath(id string) (string, error) {
	parsed, err := uuid.Parse(id)
	if err != nil || parsed.String() != id || parsed == uuid.Nil {
		return "", buserr.New("ErrClusterBackupID")
	}
	return filepath.Join(clusterBackupRoot(), id+"."+clusterarchive.ArchiveFormat), nil
}

func validClusterBackupFileName(name string) bool {
	return len(name) <= 255 && utf8.ValidString(name) &&
		strings.HasSuffix(strings.ToLower(name), "."+clusterarchive.ArchiveFormat) &&
		!strings.ContainsAny(name, `/\`) && strings.IndexFunc(name, unicode.IsControl) == -1
}

func namedClusterBackupFile(dir *os.File) (string, error) {
	entries, err := dir.ReadDir(2)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if len(entries) == 0 {
		return "", nil
	}
	if len(entries) != 1 || !entries[0].Type().IsRegular() || !validClusterBackupFileName(entries[0].Name()) {
		return "", buserr.New("ErrClusterBackupRegularFile")
	}
	return entries[0].Name(), nil
}

func OpenClusterBackup(id string) (*os.File, error) {
	path, err := clusterBackupPath(id)
	if err != nil {
		return nil, err
	}
	const openFlags = os.O_RDONLY | unix.O_NOFOLLOW | unix.O_NONBLOCK
	dir, err := os.OpenFile(filepath.Join(clusterBackupRoot(), id), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_DIRECTORY, 0)
	if os.IsNotExist(err) {
		return openRegularClusterBackup(os.OpenFile(path, openFlags, 0))
	}
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	name, err := namedClusterBackupFile(dir)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return nil, os.ErrNotExist
	}
	fd, err := unix.Openat(int(dir.Fd()), name, openFlags|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return openRegularClusterBackup(os.NewFile(uintptr(fd), filepath.Join(dir.Name(), name)), nil)
}

func openRegularClusterBackup(file *os.File, err error) (*os.File, error) {
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		if err != nil {
			return nil, err
		}
		return nil, buserr.New("ErrClusterBackupRegularFile")
	}
	return file, nil
}

func DeleteClusterBackup(id string) error {
	path, err := clusterBackupPath(id)
	if err != nil {
		return err
	}
	unlock, err := lockClusterBackupArtifact(id)
	if err != nil {
		return err
	}
	defer unlock()

	dir, err := os.OpenFile(filepath.Join(clusterBackupRoot(), id), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_DIRECTORY, 0)
	if err == nil {
		defer dir.Close()
		name, err := namedClusterBackupFile(dir)
		if err != nil {
			return err
		}
		if name != "" {
			if err := unix.Unlinkat(int(dir.Fd()), name, 0); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		if err := unix.Rmdir(dir.Name()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}

	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return buserr.New("ErrClusterBackupRegularFile")
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func lockClusterBackupArtifact(id string) (func(), error) {
	if _, locked := clusterBackupLocks.LoadOrStore(id, struct{}{}); locked {
		return nil, buserr.New("TaskIsExecuting")
	}
	return func() { clusterBackupLocks.Delete(id) }, nil
}

func saveClusterBackup(ctx context.Context, id, password, fileName string, verify bool, write func(io.Writer) (clusterarchive.Manifest, bool, error)) (ClusterBackupArtifact, error) {
	if err := ctx.Err(); err != nil {
		return ClusterBackupArtifact{}, err
	}
	reserved := id != ""
	if !reserved {
		id = uuid.NewString()
	}
	dest, err := clusterBackupPath(id)
	if err != nil {
		return ClusterBackupArtifact{}, err
	}
	unlock, err := lockClusterBackupArtifact(id)
	if err != nil {
		return ClusterBackupArtifact{}, err
	}
	defer unlock()
	archiveDir := filepath.Join(clusterBackupRoot(), id)
	for _, path := range []string{dest, archiveDir} {
		if _, err := os.Lstat(path); err == nil {
			return ClusterBackupArtifact{}, os.ErrExist
		} else if !os.IsNotExist(err) {
			return ClusterBackupArtifact{}, err
		}
	}
	if err := os.MkdirAll(clusterBackupRoot(), 0700); err != nil {
		return ClusterBackupArtifact{}, err
	}
	file, err := os.CreateTemp(clusterBackupRoot(), ".backup-")
	if err != nil {
		return ClusterBackupArtifact{}, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	manifest, encrypted, err := write(file)
	if err != nil {
		return ClusterBackupArtifact{}, err
	}
	if err := ctx.Err(); err != nil {
		return ClusterBackupArtifact{}, err
	}
	if err := file.Sync(); err != nil {
		return ClusterBackupArtifact{}, err
	}
	if verify {
		if err := verifyClusterBackup(ctx, file, manifest.Digest, password, encrypted); err != nil {
			return ClusterBackupArtifact{}, err
		}
	}
	if err := file.Close(); err != nil {
		return ClusterBackupArtifact{}, err
	}
	if err := ctx.Err(); err != nil {
		return ClusterBackupArtifact{}, err
	}
	if fileName != "" {
		if !validClusterBackupFileName(fileName) {
			fileName = filepath.Base(dest)
		}
		if _, err := os.Lstat(dest); err == nil {
			return ClusterBackupArtifact{}, os.ErrExist
		} else if !os.IsNotExist(err) {
			return ClusterBackupArtifact{}, err
		}
		if err := os.Mkdir(archiveDir, 0700); err != nil {
			return ClusterBackupArtifact{}, err
		}
		dest = filepath.Join(archiveDir, fileName)
	}
	if reserved {
		err = os.Link(file.Name(), dest)
	} else {
		err = os.Rename(file.Name(), dest)
	}
	if err != nil {
		if fileName != "" {
			_ = unix.Rmdir(archiveDir)
		}
		return ClusterBackupArtifact{}, err
	}
	return ClusterBackupArtifact{ID: id, FileName: fileName, Manifest: manifest, ArchiveFormat: clusterarchive.ArchiveFormat, Encrypted: encrypted}, nil
}

func ImportClusterBackup(ctx context.Context, archive io.Reader, password, app, fileName string) (ClusterBackupArtifact, error) {
	return saveClusterBackup(ctx, "", password, fileName, false, func(out io.Writer) (clusterarchive.Manifest, bool, error) {
		manifest, encrypted, err := clusterarchive.Unpack(ctx, io.TeeReader(archive, out), io.Discard, password)
		if err != nil {
			return clusterarchive.Manifest{}, false, err
		}
		if manifest.App != app {
			return clusterarchive.Manifest{}, false, buserr.New("ErrClusterBackupEngineMismatch")
		}
		return manifest, encrypted, nil
	})
}

func ImportClusterBackupFile(ctx context.Context, path, password, app string) (ClusterBackupArtifact, error) {
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) || !strings.HasSuffix(strings.ToLower(path), "."+clusterarchive.ArchiveFormat) {
		return ClusterBackupArtifact{}, buserr.New("ErrClusterBackupSelectFile")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return ClusterBackupArtifact{}, err
	}
	if files.ShouldFilterSensitivePath(path) || files.ShouldFilterSensitivePath(resolved) || files.ShouldDenySensitiveFileRead(path) {
		return ClusterBackupArtifact{}, buserr.New("ErrClusterBackupFileInaccessible")
	}
	info, err := os.Lstat(resolved)
	if err != nil {
		return ClusterBackupArtifact{}, err
	}
	if !info.Mode().IsRegular() {
		return ClusterBackupArtifact{}, buserr.New("ErrClusterBackupRegularFile")
	}
	file, err := os.OpenFile(resolved, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return ClusterBackupArtifact{}, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return ClusterBackupArtifact{}, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return ClusterBackupArtifact{}, buserr.New("ErrClusterBackupFileChanged")
	}
	return ImportClusterBackup(ctx, file, password, app, filepath.Base(path))
}

func CreateClusterBackup(ctx context.Context, installID uint, password string, verify bool, artifactID, fileName string) (ClusterBackupArtifact, error) {
	if artifactID != "" && !verify {
		return ClusterBackupArtifact{}, buserr.New("ErrClusterBackupID")
	}
	install, err := appInstallRepo.GetFirst(repo.WithByID(installID))
	if err != nil {
		return ClusterBackupArtifact{}, err
	}
	if install.ID != installID || !constant.IsClusterApp(install.App.Key) || !strings.HasSuffix(install.Version, "-master") {
		return ClusterBackupArtifact{}, buserr.New("ErrClusterBackupNotPrimary")
	}
	if err := guardClusterUpgradeRecovery(install); err != nil {
		return ClusterBackupArtifact{}, err
	}
	if err := guardClusterRestoreCredentials(install); err != nil {
		return ClusterBackupArtifact{}, err
	}
	source, err := repo.NewClusterDatabase(install)
	if err != nil {
		return ClusterBackupArtifact{}, clusterDatabaseError(err)
	}
	return saveClusterBackup(ctx, artifactID, password, fileName, verify, func(out io.Writer) (clusterarchive.Manifest, bool, error) {
		payload, err := os.CreateTemp(clusterBackupRoot(), ".payload-")
		if err != nil {
			return clusterarchive.Manifest{}, false, err
		}
		defer os.Remove(payload.Name())
		defer payload.Close()
		engine, format, err := captureClusterBackup(ctx, source, payload)
		if err != nil {
			return clusterarchive.Manifest{}, false, clusterDatabaseError(err)
		}
		if err := payload.Close(); err != nil {
			return clusterarchive.Manifest{}, false, err
		}
		manifest, err := clusterarchive.Pack(ctx, out, payload.Name(), clusterarchive.Manifest{
			App: install.App.Key, Template: install.Version, EngineVersion: engine, Format: format,
			CreatedAt: time.Now().UTC(),
		}, password)
		return manifest, password != "", err
	})
}

func captureClusterBackup(ctx context.Context, db repo.ClusterDatabase, out io.Writer) (string, string, error) {
	version, err := db.Version(ctx, db.AdminPassword())
	if err != nil {
		return "", "", err
	}
	switch db.Install.App.Key {
	case constant.AppMysqlCluster:
		nonInnoDB, err := db.MySQLNonInnoDBTableCount(ctx)
		if err != nil {
			return "", "", err
		}
		if nonInnoDB != "0" {
			return "", "", buserr.New("ErrClusterBackupMySQLInnoDB")
		}
		return version, "sql", db.DumpMySQL(ctx, out)
	case constant.AppPostgresqlCluster:
		recovery, err := db.PostgresRecovery(ctx)
		if err != nil {
			return "", "", err
		}
		if recovery != "f" {
			return "", "", buserr.New("ErrClusterBackupPostgresRecovery")
		}
		spaces, err := db.PostgresCustomTablespaceCount(ctx)
		if err != nil {
			return "", "", err
		}
		if spaces != "0" {
			return "", "", buserr.New("ErrClusterBackupPostgresTablespaces")
		}
		user := db.Env(clusterReplicationUser)
		if user == "" {
			return "", "", buserr.New("ErrClusterBackupPostgresReplicationCredentials")
		}
		return version, "basebackup", db.DumpPostgres(ctx, out, user, db.Env(clusterReplicationPassword))
	case constant.AppRedisCluster:
		role, err := db.RedisRole(ctx)
		if err != nil {
			return "", "", err
		}
		if role != "master" {
			return "", "", buserr.New("ErrClusterBackupRedisNotPrimary")
		}
		if version == "" {
			return "", "", buserr.New("ErrClusterBackupRedisVersion")
		}
		return version, "rdb", db.DumpRedis(ctx, out)
	default:
		return "", "", buserr.New("ErrClusterBackupUnsupportedEngine")
	}
}

func verifyClusterBackup(ctx context.Context, archive io.ReadSeeker, digest, passphrase string, encrypted bool) error {
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return err
	}
	manifest, actualEncrypted, err := clusterarchive.Unpack(ctx, archive, io.Discard, passphrase)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err != nil {
		return err
	}
	if manifest.Digest != digest || actualEncrypted != encrypted {
		return clusterarchive.ErrChecksum
	}
	return nil
}
