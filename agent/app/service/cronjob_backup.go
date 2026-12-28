package service

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/i18n"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

func (u *CronjobService) handleApp(cronjob model.Cronjob, startTime time.Time, taskItem *task.Task) error {
	apps := slices.DeleteFunc(loadAppsForJob(cronjob), func(app model.AppInstall) bool {
		return constant.IsClusterApp(app.App.Key)
	})
	if len(apps) == 0 {
		addSkipTask("App", taskItem)
		return nil
	}
	accountMap := NewBackupClientMap(strings.Split(cronjob.SourceAccountIDs, ","))
	if !accountMap[fmt.Sprintf("%d", cronjob.DownloadAccountID)].isOk {
		return buserr.New(i18n.GetMsgWithDetail("LoadBackupFailed", accountMap[fmt.Sprintf("%d", cronjob.DownloadAccountID)].message))
	}
	for _, app := range apps {
		retry := 0
		taskItem.AddSubTaskWithOps(task.GetTaskName(app.Name, task.TaskBackup, task.TaskScopeCronjob), func(task *task.Task) error {
			var record model.BackupRecord
			record.Status = constant.StatusSuccess
			record.From = "cronjob"
			record.Type = "app"
			record.CronjobID = cronjob.ID
			record.Name = app.App.Key
			record.DetailName = app.Name
			record.DownloadAccountID, record.SourceAccountIDs = cronjob.DownloadAccountID, cronjob.SourceAccountIDs
			backupDir := path.Join(global.Dir.LocalBackupDir, fmt.Sprintf("tmp/app/%s/%s", app.App.Key, app.Name))
			record.FileName = simplifiedFileName(fmt.Sprintf("app_%s_%s.tar.gz", app.Name, startTime.Format(constant.DateTimeSlimLayout)+common.RandStrAndNum(5)))
			if err := doAppBackup(&app, task, backupDir, record.FileName, cronjob.ExclusionRules, cronjob.Secret); err != nil {
				if retry < int(cronjob.RetryTimes) || !cronjob.IgnoreErr {
					retry++
					return err
				} else {
					task.Log(i18n.GetMsgWithDetail("IgnoreBackupErr", err.Error()))
					cleanAccountMap(accountMap)
					return nil
				}
			}

			src := path.Join(backupDir, record.FileName)
			dst := strings.TrimPrefix(src, global.Dir.LocalBackupDir+"/tmp/")
			if err := uploadWithMap(*task, accountMap, src, dst, cronjob.SourceAccountIDs, cronjob.DownloadAccountID, cronjob.RetryTimes, true); err != nil {
				if retry < int(cronjob.RetryTimes) || !cronjob.IgnoreErr {
					retry++
					return err
				}
				task.Log(i18n.GetMsgWithDetail("IgnoreUploadErr", err.Error()))
				cleanAccountMap(accountMap)
				return nil
			}
			record.FileDir = path.Dir(dst)
			if err := backupRepo.CreateRecord(&record); err != nil {
				global.LOG.Errorf("save backup record failed, err: %v", err)
				return err
			}
			u.removeExpiredBackup(cronjob, accountMap, record)
			cleanAccountMap(accountMap)
			return nil
		}, nil, int(cronjob.RetryTimes), time.Duration(cronjob.Timeout)*time.Second)
	}
	return nil
}

func (u *CronjobService) handleWebsite(cronjob model.Cronjob, startTime time.Time, taskItem *task.Task) error {
	webs, err := loadWebsForJob(cronjob)
	if err != nil {
		return err
	}
	if len(webs) == 0 {
		addSkipTask("Website", taskItem)
		return nil
	}
	accountMap := NewBackupClientMap(strings.Split(cronjob.SourceAccountIDs, ","))
	if !accountMap[fmt.Sprintf("%d", cronjob.DownloadAccountID)].isOk {
		return buserr.New(i18n.GetMsgWithDetail("LoadBackupFailed", accountMap[fmt.Sprintf("%d", cronjob.DownloadAccountID)].message))
	}
	for _, web := range webs {
		retry := 0
		taskItem.AddSubTaskWithOps(task.GetTaskName(web.Alias, task.TaskBackup, task.TaskScopeCronjob), func(task *task.Task) error {
			var record model.BackupRecord
			record.Status = constant.StatusSuccess
			record.From = "cronjob"
			record.Type = "website"
			record.CronjobID = cronjob.ID
			record.Name = web.Alias
			record.DetailName = web.Alias
			record.DownloadAccountID, record.SourceAccountIDs = cronjob.DownloadAccountID, cronjob.SourceAccountIDs
			backupDir := path.Join(global.Dir.LocalBackupDir, fmt.Sprintf("tmp/website/%s", web.Alias))
			record.FileName = simplifiedFileName(fmt.Sprintf("website_%s_%s.tar.gz", web.Alias, startTime.Format(constant.DateTimeSlimLayout)+common.RandStrAndNum(5)))

			if err := doWebsiteBackup(&web, taskItem, backupDir, record.FileName, cronjob.ExclusionRules, cronjob.Secret); err != nil {
				if retry < int(cronjob.RetryTimes) || !cronjob.IgnoreErr {
					retry++
					return err
				} else {
					task.Log(i18n.GetMsgWithDetail("IgnoreBackupErr", err.Error()))
					cleanAccountMap(accountMap)
					return nil
				}
			}

			src := path.Join(backupDir, record.FileName)
			dst := strings.TrimPrefix(src, global.Dir.LocalBackupDir+"/tmp/")
			if err := uploadWithMap(*task, accountMap, src, dst, cronjob.SourceAccountIDs, cronjob.DownloadAccountID, cronjob.RetryTimes, true); err != nil {
				if retry < int(cronjob.RetryTimes) || !cronjob.IgnoreErr {
					retry++
					return err
				}
				task.Log(i18n.GetMsgWithDetail("IgnoreUploadErr", err.Error()))
				cleanAccountMap(accountMap)
				return nil
			}
			record.FileDir = path.Dir(dst)
			if err := backupRepo.CreateRecord(&record); err != nil {
				global.LOG.Errorf("save backup record failed, err: %v", err)
				return err
			}
			u.removeExpiredBackup(cronjob, accountMap, record)
			cleanAccountMap(accountMap)
			return nil
		}, nil, int(cronjob.RetryTimes), time.Duration(cronjob.Timeout)*time.Second)
	}
	return nil
}

func (u *CronjobService) handleDatabase(cronjob model.Cronjob, startTime time.Time, taskItem *task.Task) error {
	dbs, err := loadDbsForJob(cronjob)
	if err != nil {
		return err
	}
	if len(dbs) == 0 {
		addSkipTask("Database", taskItem)
		return nil
	}
	accountMap := NewBackupClientMap(strings.Split(cronjob.SourceAccountIDs, ","))
	if !accountMap[fmt.Sprintf("%d", cronjob.DownloadAccountID)].isOk {
		return buserr.New(i18n.GetMsgWithDetail("LoadBackupFailed", accountMap[fmt.Sprintf("%d", cronjob.DownloadAccountID)].message))
	}
	for _, dbInfo := range dbs {
		retry := 0
		itemName := fmt.Sprintf("%s[%s] - %s", dbInfo.Database, dbInfo.DBType, dbInfo.Name)
		taskItem.AddSubTaskWithOps(task.GetTaskName(itemName, task.TaskBackup, task.TaskScopeCronjob), func(task *task.Task) error {
			var record model.BackupRecord
			record.Status = constant.StatusSuccess
			record.From = "cronjob"
			record.Type = dbInfo.DBType
			record.CronjobID = cronjob.ID
			record.Name = dbInfo.Database
			record.DetailName = dbInfo.Name
			record.DownloadAccountID, record.SourceAccountIDs = cronjob.DownloadAccountID, cronjob.SourceAccountIDs
			record.Args = encodeBackupArgs(dbInfo.Args)

			backupDir := path.Join(global.Dir.LocalBackupDir, fmt.Sprintf("tmp/database/%s/%s/%s", dbInfo.DBType, record.Name, dbInfo.Name))
			switch dbInfo.DBType {
			case constant.AppMongodb:
				record.FileName = simplifiedFileName(fmt.Sprintf(
					"db_%s_%s.gz",
					dbInfo.Name,
					startTime.Format(constant.DateTimeSlimLayout)+common.RandStrAndNum(5),
				))
			default:
				record.FileName = simplifiedFileName(fmt.Sprintf(
					"db_%s_%s.sql.gz",
					dbInfo.Name,
					startTime.Format(constant.DateTimeSlimLayout)+common.RandStrAndNum(5),
				))
			}
			if cronjob.DBType == "mysql" || cronjob.DBType == "mariadb" || cronjob.DBType == "mysql-cluster" {
				if err := doMysqlBackup(dbInfo, backupDir, record.FileName, cronjob.Secret); err != nil {
					if retry < int(cronjob.RetryTimes) || !cronjob.IgnoreErr {
						retry++
						return err
					} else {
						task.Log(i18n.GetMsgWithDetail("IgnoreBackupErr", err.Error()))
						cleanAccountMap(accountMap)
						return nil
					}
				}
			} else if cronjob.DBType == constant.AppMongodb {
				if err := doMongodbBackup(dbInfo.Database, dbInfo.DBType, dbInfo.Name, backupDir, record.FileName, cronjob.Secret, task); err != nil {
					if retry < int(cronjob.RetryTimes) || !cronjob.IgnoreErr {
						retry++
						return err
					} else {
						task.Log(i18n.GetMsgWithDetail("IgnoreBackupErr", err.Error()))
						cleanAccountMap(accountMap)
						return nil
					}
				}
			} else {
				if err := doPostgresqlBackup(dbInfo, backupDir, record.FileName, cronjob.Secret, taskItem); err != nil {
					if retry < int(cronjob.RetryTimes) || !cronjob.IgnoreErr {
						retry++
						return err
					} else {
						task.Log(i18n.GetMsgWithDetail("IgnoreBackupErr", err.Error()))
						cleanAccountMap(accountMap)
						return nil
					}
				}
			}

			src := path.Join(backupDir, record.FileName)
			dst := strings.TrimPrefix(src, global.Dir.LocalBackupDir+"/tmp/")
			if err := uploadWithMap(*task, accountMap, src, dst, cronjob.SourceAccountIDs, cronjob.DownloadAccountID, cronjob.RetryTimes, true); err != nil {
				if retry < int(cronjob.RetryTimes) || !cronjob.IgnoreErr {
					retry++
					return err
				}
				task.Log(i18n.GetMsgWithDetail("IgnoreUploadErr", err.Error()))
				cleanAccountMap(accountMap)
				return nil
			}
			record.FileDir = path.Dir(dst)
			if err := backupRepo.CreateRecord(&record); err != nil {
				global.LOG.Errorf("save backup record failed, err: %v", err)
				return err
			}
			u.removeExpiredBackup(cronjob, accountMap, record)
			cleanAccountMap(accountMap)
			return nil
		}, nil, int(cronjob.RetryTimes), time.Duration(cronjob.Timeout)*time.Second)
	}
	return nil
}

func (u *CronjobService) handleDirectory(job model.Cronjob, start time.Time, t *task.Task) error {
	sources := []string{job.SourceDir}
	exclusions := job.ExclusionRules
	if !job.IsDir {
		sources = strings.Split(job.SourceDir, ",")
		exclusions = ""
	}
	stem := start.Format(constant.DateTimeSlimLayout) + "_" + uuid.NewString()
	if len(sources) == 1 {
		dirs := strings.Split(filepath.ToSlash(filepath.Clean(job.SourceDir)), "/")
		label := strings.Join(dirs[max(0, len(dirs)-3):], "_")
		stem = archiveLabel(simplifiedFileName(label)) + "_" + stem
	}
	name := backupArchiveName(stem, job.CompressType)
	return u.scheduleArchive(job, t, job.SourceDir, path.Join("directory", job.Name, name), func(ctx context.Context, dst string) error {
		t.Logf("Backup: %s, Excludes: %s", job.SourceDir, exclusions)
		return files.BackupArchive(ctx, sources, dst, job.Secret, exclusions)
	})
}

func (u *CronjobService) handleSystemLog(job model.Cronjob, start time.Time, t *task.Task) error {
	id := start.Format(constant.DateTimeSlimLayout) + "_" + uuid.NewString()
	name := backupArchiveName("system_log_"+id, job.CompressType)
	return u.scheduleArchive(job, t, i18n.GetMsgByKey("SystemLog"), path.Join("log", name), func(ctx context.Context, dst string) error {
		return handleBackupLogs(ctx, t, path.Join(path.Dir(dst), id), name, job.Secret)
	})
}

// Keep one remote name per job execution but isolate temporary files and upload
// flags per attempt, including a retry after a failed record insert.
func (u *CronjobService) scheduleArchive(job model.Cronjob, t *task.Task, label, dst string, write func(context.Context, string) error) error {
	clients := NewBackupClientMap(strings.Split(job.SourceAccountIDs, ","))
	primary := clients[strconv.FormatUint(uint64(job.DownloadAccountID), 10)]
	if !primary.isOk {
		return buserr.New(i18n.GetMsgWithDetail("LoadBackupFailed", primary.message))
	}
	if !filepath.IsLocal(dst) {
		return fmt.Errorf("invalid backup path %q", dst)
	}
	t.AddSubTaskWithContext(task.GetTaskName(label, task.TaskBackup, task.TaskScopeCronjob), func(ctx context.Context, attempt *task.Task) error {
		// Own the attempt deadline here: the scheduler must wait for the upload
		// and deferred cleanup to finish before starting another attempt.
		if job.Timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, time.Duration(job.Timeout)*time.Second)
			defer cancel()
		}
		base := path.Join(global.Dir.LocalBackupDir, "tmp", job.Type)
		if err := os.MkdirAll(base, 0700); err != nil {
			return err
		}
		tmp, err := os.MkdirTemp(base, ".archive-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		src := path.Join(tmp, path.Base(dst))
		if err := write(ctx, src); err != nil {
			return err
		}
		record, err := uploadScheduledArchive(ctx, attempt, job, maps.Clone(clients), src, dst)
		if err != nil {
			return err
		}
		u.removeExpiredBackup(job, clients, record)
		return nil
	}, nil, int(job.RetryTimes), 0)
	return nil
}

// Each execution owns a UUID-qualified object name. Roll back only uploads
// acknowledged by this attempt, never every account configured on the job.
func uploadScheduledArchive(ctx context.Context, t *task.Task, job model.Cronjob, accounts map[string]backupClientHelper, src, dst string) (model.BackupRecord, error) {
	var record model.BackupRecord
	// Publish local copies from a private directory on the destination
	// filesystem. A canceled cp must not leave a partial file for the retry.
	localTargets := make(map[string]string)
	for id, account := range accounts {
		if !account.isOk || account.accountType != constant.Local {
			continue
		}
		target := path.Join(account.backupPath, dst)
		if err := os.MkdirAll(path.Dir(target), 0700); err != nil {
			account.isOk, account.message = false, err.Error()
		} else if _, err := os.Lstat(target); !os.IsNotExist(err) {
			account.isOk, account.message = false, fmt.Sprintf("backup destination unavailable: %s", target)
		} else if temp, err := os.MkdirTemp(path.Dir(target), ".upload-"); err != nil {
			account.isOk, account.message = false, err.Error()
		} else {
			defer os.RemoveAll(temp)
			localTargets[id] = target
			account.backupPath = temp
		}
		accounts[id] = account
	}
	err := uploadWithMapWithContext(ctx, *t, accounts, src, dst, job.SourceAccountIDs, job.DownloadAccountID, job.RetryTimes, false, false)
	var uploaded []string
	for _, id := range strings.Split(job.SourceAccountIDs, ",") {
		account := accounts[id]
		if target, local := localTargets[id]; local && account.hasBackup {
			if err != nil || ctx.Err() != nil {
				continue
			}
			if publishErr := os.Rename(path.Join(account.backupPath, dst), target); publishErr != nil {
				t.Logf("Failed to publish backup %s: %v", target, publishErr)
				continue
			}
		}
		if account.hasBackup {
			uploaded = append(uploaded, id)
		} else if id != "" {
			t.Logf("Backup unavailable on account %s: %s", id, dst)
		}
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil && !slices.Contains(uploaded, strconv.FormatUint(uint64(job.DownloadAccountID), 10)) {
		err = fmt.Errorf("missing primary backup for %s", dst)
	}
	if err == nil {
		record = model.BackupRecord{
			Status: constant.StatusSuccess, From: "cronjob", Type: job.Type, CronjobID: job.ID, Name: job.Name,
			DownloadAccountID: job.DownloadAccountID, SourceAccountIDs: strings.Join(uploaded, ","),
			FileDir: path.Dir(dst), FileName: path.Base(dst),
		}
		err = backupRepo.CreateRecord(&record)
	}
	if err != nil {
		for _, id := range uploaded {
			account := accounts[id]
			target := path.Join(account.backupPath, dst)
			var cleanupErr error
			if local, ok := localTargets[id]; ok {
				target = local
				cleanupErr = os.Remove(target)
			} else {
				_, cleanupErr = account.client.Delete(target)
			}
			if cleanupErr != nil {
				t.Logf("Failed to remove unrecorded backup %s on account %s: %v", target, id, cleanupErr)
			}
		}
	}
	return record, err
}

func (u *CronjobService) handleSnapshot(cronjob model.Cronjob, jobRecord model.JobRecords, taskItem *task.Task) error {
	accountMap := NewBackupClientMap(strings.Split(cronjob.SourceAccountIDs, ","))
	if !accountMap[fmt.Sprintf("%d", cronjob.DownloadAccountID)].isOk {
		return buserr.New(i18n.GetMsgWithDetail("LoadBackupFailed", accountMap[fmt.Sprintf("%d", cronjob.DownloadAccountID)].message))
	}
	var record model.BackupRecord
	record.Status = constant.StatusSuccess
	record.From = "cronjob"
	record.Type = "snapshot"
	record.CronjobID = cronjob.ID
	record.Name = cronjob.Name
	record.DownloadAccountID, record.SourceAccountIDs = cronjob.DownloadAccountID, cronjob.SourceAccountIDs
	record.FileDir = "system_snapshot"

	versionItem, _ := settingRepo.Get(settingRepo.WithByKey("SystemVersion"))
	scope := "core"
	if !global.IsMaster {
		scope = "agent"
	}

	itemData, err := loadSnapWithRule(cronjob)
	if err != nil {
		return err
	}
	req := dto.SnapshotCreate{
		Name:    fmt.Sprintf("snapshot-1panel-%s-%s-linux-%s-%s", scope, versionItem.Value, loadOs(), jobRecord.StartTime.Format(constant.DateTimeSlimLayout)+common.RandStrAndNum(5)),
		Secret:  cronjob.Secret,
		TaskID:  jobRecord.TaskID,
		Timeout: cronjob.Timeout,

		SourceAccountIDs:  record.SourceAccountIDs,
		DownloadAccountID: cronjob.DownloadAccountID,
		AppData:           itemData.AppData,
		PanelData:         itemData.PanelData,
		BackupData:        itemData.BackupData,
		WithDockerConf:    true,
		WithMonitorData:   true,
		WithLoginLog:      true,
		WithOperationLog:  true,
		WithSystemLog:     true,
		WithTaskLog:       true,
		IgnoreFiles:       strings.Split(cronjob.ExclusionRules, ","),
	}

	if err := NewISnapshotService().SnapshotCreate(taskItem, req, jobRecord.ID, cronjob.RetryTimes); err != nil {
		return err
	}
	record.FileName = req.Name + ".tar.gz"

	if err := backupRepo.CreateRecord(&record); err != nil {
		global.LOG.Errorf("save backup record failed, err: %v", err)
		return err
	}
	u.removeExpiredBackup(cronjob, accountMap, record)
	return nil
}

func loadAppsForJob(cronjob model.Cronjob) []model.AppInstall {
	var apps []model.AppInstall
	if cronjob.AppID == "all" {
		apps, _ = appInstallRepo.ListBy(context.Background())
	} else {
		appIds := strings.Split(cronjob.AppID, ",")
		var idItems []uint
		for i := 0; i < len(appIds); i++ {
			itemID, _ := strconv.Atoi(appIds[i])
			idItems = append(idItems, uint(itemID))
		}
		appItems, _ := appInstallRepo.ListBy(context.Background(), repo.WithByIDs(idItems))
		apps = appItems
	}
	return apps
}

type DatabaseHelper struct {
	ID       uint
	DBType   string
	Database string
	Name     string
	Args     []string
}

func addSkipTask(source string, taskItem *task.Task) {
	taskItem.AddSubTask(task.GetTaskName(i18n.GetMsgByKey(source), task.TaskBackup, task.TaskScopeCronjob), func(task *task.Task) error {
		taskItem.Log(i18n.GetMsgByKey("NoSuchResource"))
		return nil
	}, nil)
	taskItem.SubTasks[len(taskItem.SubTasks)-1].StepAlias = cronJobSkippedStep
}

func loadDbsForJob(cronjob model.Cronjob) ([]DatabaseHelper, error) {
	var ids []uint
	if cronjob.DBName != "all" {
		for _, raw := range strings.Split(cronjob.DBName, ",") {
			id, err := strconv.ParseUint(raw, 10, strconv.IntSize)
			if err != nil || id == 0 {
				return nil, fmt.Errorf("invalid database selection for task %q", cronjob.Name)
			}
			ids = append(ids, uint(id))
		}
	}
	items, err := listDatabaseItems(cronjob.DBType, ids)
	if err != nil {
		return nil, err
	}
	if ids != nil && len(items) != len(ids) {
		return nil, fmt.Errorf("one or more selected %s databases are unavailable for task %q", cronjob.DBType, cronjob.Name)
	}
	args := strings.Split(cronjob.Args, ",")
	dbs := make([]DatabaseHelper, 0, len(items))
	for _, item := range items {
		dbs = append(dbs, DatabaseHelper{ID: item.ID, DBType: cronjob.DBType, Database: item.Database, Name: item.Name, Args: args})
	}
	return dbs, nil
}

func handleBackupLogs(ctx context.Context, taskItem *task.Task, targetDir, fileName string, secret string) error {
	if err := os.MkdirAll(path.Dir(targetDir), 0700); err != nil {
		return err
	}
	if err := os.Mkdir(targetDir, 0700); err != nil {
		return err
	}
	defer os.RemoveAll(targetDir)
	websites, err := websiteRepo.List()
	if err != nil {
		return err
	}
	webRoot := GetOpenrestyDir(SitesRootDir)
	for _, site := range websites {
		if !filepath.IsLocal(site.Alias) || filepath.Base(site.Alias) != site.Alias || site.Alias == "." {
			return fmt.Errorf("invalid site alias %q", site.Alias)
		}
		taskItem.Logf("%s Website logs %s...", i18n.GetMsgByKey("TaskBackup"), site.Alias)
		dst := path.Join(targetDir, "website", site.Alias)
		if err := copyLogDirectory(ctx, path.Join(webRoot, site.Alias, "log"), dst, nil); err != nil {
			return err
		}
		for _, base := range []string{"log/website", "tmp/log/website"} {
			src := path.Join(global.Dir.LocalBackupDir, base, site.Alias)
			if _, err := os.Lstat(src); os.IsNotExist(err) {
				continue
			}
			if err := copyLogDirectory(ctx, src, path.Join(dst, "rotated", path.Dir(base)), nil); err != nil {
				return err
			}
		}
	}
	taskItem.Logf("%s System logs...", i18n.GetMsgByKey("TaskBackup"))
	if err := copyLogDirectory(ctx, global.Dir.LogDir, path.Join(targetDir, "system"), nil); err != nil {
		return err
	}
	taskItem.Logf("%s SSH logs...", i18n.GetMsgByKey("TaskBackup"))
	if err := copyLogDirectory(ctx, "/var/log", path.Join(targetDir, "login"), func(name string) bool {
		return strings.HasPrefix(name, "secure") || strings.HasPrefix(name, "auth.log")
	}); err != nil {
		return err
	}
	return files.BackupArchive(ctx, []string{targetDir}, path.Join(path.Dir(targetDir), fileName), secret, "")
}

func copyLogDirectory(ctx context.Context, src, dst string, include func(string) bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0700); err != nil {
		return err
	}
	dir, err := os.OpenFile(src, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || (include != nil && !include(name)) {
			continue
		}
		fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("open log %q: %w", name, err)
		}
		file := os.NewFile(uintptr(fd), name)
		info, err := file.Stat()
		if err == nil && info.Mode().IsRegular() {
			err = files.CopyBackupSnapshot(ctx, file, path.Join(dst, name), info.Size())
		}
		file.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func loadSnapWithRule(cronjob model.Cronjob) (dto.SnapshotData, error) {
	itemData, err := NewISnapshotService().LoadSnapshotData()
	if err != nil {
		return itemData, err
	}

	if len(cronjob.SnapshotRule) == 0 {
		return itemData, nil
	}
	var snapRule dto.SnapshotRule
	if err := json.Unmarshal([]byte(cronjob.SnapshotRule), &snapRule); err != nil {
		return itemData, err
	}
	if len(snapRule.IgnoreAppIDs) == 0 && !snapRule.WithImage {
		return itemData, nil
	}

	var ignoreApps []model.AppInstall
	if len(snapRule.IgnoreAppIDs) != 0 {
		ignoreApps, _ = appInstallRepo.ListBy(context.Background(), repo.WithByIDs(snapRule.IgnoreAppIDs))
	}
	if len(ignoreApps) == 0 && !snapRule.WithImage {
		return itemData, nil
	}
	for i := 0; i < len(itemData.AppData); i++ {
		isIgnore := false
		for _, ignore := range ignoreApps {
			if ignore.App.Key == itemData.AppData[i].Key && ignore.Name == itemData.AppData[i].Name {
				isIgnore = true
				itemData.AppData[i].IsCheck = false
				for j := 0; j < len(itemData.AppData[i].Children); j++ {
					if itemData.AppData[i].Children[j].Label == "appData" {
						itemData.AppData[i].Children[j].IsCheck = false
					}
				}
				break
			}
		}
		if snapRule.WithImage && !isIgnore {
			for j := 0; j < len(itemData.AppData[i].Children); j++ {
				if itemData.AppData[i].Children[j].Label == "appImage" {
					itemData.AppData[i].Children[j].IsCheck = true
				}
			}
		}
	}
	return itemData, nil
}

// Reserve space for job ID, rotation marker, timestamp and archive extension
// within a 255-byte filename, without splitting a UTF-8 character.
func archiveLabel(label string) string {
	if len(label) <= 160 {
		return label
	}
	return strings.ToValidUTF8(label[:160], "")
}

func simplifiedFileName(name string) string {
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, ":", "_")
	name = strings.ReplaceAll(name, "*", "_")
	name = strings.ReplaceAll(name, "?", "_")
	name = strings.ReplaceAll(name, "\"", "_")
	name = strings.ReplaceAll(name, "<", "_")
	name = strings.ReplaceAll(name, ">", "_")
	name = strings.ReplaceAll(name, "|", "_")
	return name
}

func cleanAccountMap(accountMap map[string]backupClientHelper) {
	for key, val := range accountMap {
		val.hasBackup = false
		accountMap[key] = val
	}
}
