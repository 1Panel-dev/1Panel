package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/i18n"
	"github.com/1Panel-dev/1Panel/agent/utils/ai_tools/vllm"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
	"github.com/1Panel-dev/1Panel/agent/utils/compose"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/1Panel-dev/1Panel/agent/utils/env"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/joho/godotenv"
	"github.com/sirupsen/logrus"
)

type appUpgradePhase int

const (
	appUpgradePreparing appUpgradePhase = iota
	appUpgradePrepared
	appUpgradeStopped
	appUpgradeBackedUp
	appUpgradeDown
	appUpgradeMutated
	appUpgradeStarted
	appUpgradeCommitted
)

var appUpgradeLocks sync.Map

const composeServiceLabel = "com.docker.compose.service"

type appUpgradeSnapshot interface {
	Restore() error
	Cleanup()
}

type upgradeFileSnapshot struct {
	installPath string
	backupPath  string
	paths       []string
	existing    map[string]bool
}

type appUpgradeContext struct {
	cluster          *ClusterUpgradeOptions
	clusterTaskID    string
	clusterProject   string
	preparedImageID  string
	redisPrimary     *container.InspectResponse
	openclawOriginal []byte
	feishuOriginal   []byte
	feishuImage      string
	feishuOldImage   string
	feishuEnabled    bool
	feishuLockPath   string
	req              request.AppInstallUpgrade
	original         model.AppInstall
	candidate        model.AppInstall
	detail           model.AppDetail

	phase                appUpgradePhase
	stopAttempted        bool
	downAttempted        bool
	redisStopUnconfirmed bool
	rollbackErr          error

	detailDir           string
	stageDir            string
	clusterImageID      string
	clusterImageVersion string
	clusterImageNoPull  bool
	envContent          []byte
	oldEnvContent       []byte
	oldDockerCompose    string
	oldImageIDs         []appImageID
	backupFile          string
	snapshot            appUpgradeSnapshot
	createdPaths        []string
}

func upgradeInstall(req request.AppInstallUpgrade) error {
	return upgradeInstallInScope(context.Background(), req, nil)
}

func upgradeInstallInScope(probeCtx context.Context, req request.AppInstallUpgrade, cluster *ClusterUpgradeRequest) error {
	install, err := appInstallRepo.GetFirst(repo.WithByID(req.InstallID))
	if err != nil {
		return err
	}
	if cluster == nil && constant.IsClusterApp(install.App.Key) {
		return buserr.New("ErrClusterAppOnly")
	}
	if install.Status == constant.StatusUpgrading && install.App.Key != "ollama" && install.App.Key != "vllm" {
		return buserr.New("TaskIsExecuting")
	}
	if _, loaded := appUpgradeLocks.LoadOrStore(install.ID, struct{}{}); loaded {
		return buserr.New("TaskIsExecuting")
	}
	releaseLock := true
	defer func() {
		if releaseLock {
			appUpgradeLocks.Delete(install.ID)
		}
	}()
	if err = task.CheckScopeTaskIsExecuting(task.TaskScopeApp, install.ID); err != nil {
		return err
	}
	if cluster != nil {
		install, err = appInstallRepo.GetSnapshot(probeCtx, req.InstallID)
		if err != nil {
			return err
		}
	}

	feishuLockPath := ""
	if install.App.Key == constant.AppOpenclaw {
		feishuLockPath = path.Join(install.GetPath(), "data/conf/openclaw.json")
		if _, busy := feishuSwitches.LoadOrStore(feishuLockPath, true); busy {
			return buserr.New("TaskIsExecuting")
		}
		defer func() {
			if releaseLock {
				feishuSwitches.Delete(feishuLockPath)
			}
		}()
	}

	var detail model.AppDetail
	var clusterRuntime *ClusterUpgradeOptions
	if cluster == nil {
		detail, err = GetAvailableAppDetail(repo.WithByID(req.DetailID), appDetailRepo.WithAppId(install.AppId))
		if err != nil {
			return err
		}
	} else {
		var runtime ClusterUpgradeOptions
		detail, runtime, _, err = loadClusterUpgradeTarget(probeCtx, install, cluster.ClusterUpgradeTarget)
		if err != nil {
			return err
		}
		if cluster.ExpectedIdentity != "" && runtime.Identity != cluster.ExpectedIdentity ||
			cluster.ExpectedSourceIdentity != "" && runtime.SourceIdentity != cluster.ExpectedSourceIdentity {
			return buserr.New("ErrClusterUpgradeRuntime")
		}
		clusterRuntime = &runtime
	}
	if !isAIGatewayUpgradeVersionAllowed(install.App.Key, install.Version, detail.Version) {
		return buserr.New("ErrAIGatewayDatabaseTypeMismatch")
	}
	if isHermesApp(install.App.Key) &&
		(!isNewerAppVersion(install.App.Key, detail.Version, install.Version) ||
			(isCrossAppVersion(install.App.Key, install.Version, detail.Version) && !install.App.CrossVersionUpdate)) {
		return buserr.New("ErrHermesUpgradeVersion")
	}
	if err = checkVllmVersionAccess(install.App.Key, detail.Version); err != nil {
		return err
	}
	if install.App.Key == vllmAppKeyForUpgrade && !isVllmUpgradeCandidate(install.Version, detail.Version, loadVllmImageFromEnv(install.Env)) {
		return errors.New("vLLM upgrade version is not supported")
	}
	if install.Version == detail.Version {
		return errors.New("two version is same")
	}

	upgradeTask, err := task.NewTaskWithOps(install.Name, task.TaskUpgrade, task.TaskScopeApp, req.TaskID, install.ID)
	if err != nil {
		return err
	}
	ctx := &appUpgradeContext{
		cluster:          clusterRuntime,
		feishuLockPath:   feishuLockPath,
		req:              req,
		original:         install,
		candidate:        install,
		detail:           detail,
		phase:            appUpgradePreparing,
		oldDockerCompose: install.DockerCompose,
	}
	if cluster != nil {
		ctx.clusterTaskID = cluster.ClusterTaskID
		ctx.preparedImageID = cluster.PreparedImageID
	}
	upgradeTask.AddSubTaskWithOps(i18n.GetMsgByKey("UpgradePrepare"), ctx.prepare, nil, 0, 0)
	upgradeTask.AddSubTaskWithOps(
		task.GetTaskName(install.Name, task.TaskUpgrade, task.TaskScopeApp),
		ctx.cutover,
		func(t *task.Task) {
			ctx.rollbackErr = ctx.rollback(t)
		},
		0,
		0,
	)

	upgradingInstall := install
	upgradingInstall.Status = constant.StatusUpgrading
	upgradingInstall.Message = ""
	if err = appInstallRepo.Save(context.Background(), &upgradingInstall); err != nil {
		return err
	}

	releaseLock = false
	go func() {
		defer appUpgradeLocks.Delete(install.ID)
		defer ctx.cleanup()
		taskErr := upgradeTask.Execute()
		if taskErr == nil {
			return
		}
		if ctx.rollbackErr != nil {
			taskErr = fmt.Errorf("%w; %s: %v", taskErr, i18n.GetMsgByKey("UpgradeRollbackFailed"), ctx.rollbackErr)
			upgradeTask.Task.ErrorMsg = taskErr.Error()
			_ = taskRepo.Update(context.Background(), upgradeTask.Task)
		}
		if !ctx.stopAttempted || ctx.rollbackErr == nil {
			restored := ctx.original
			_ = appInstallRepo.Save(context.Background(), &restored)
			return
		}
		failed := ctx.original
		failed.Status = constant.StatusUpgradeErr
		failed.Message = taskErr.Error()
		_ = appInstallRepo.Save(context.Background(), &failed)
	}()
	return nil
}

func (u *appUpgradeContext) stageUpgradeConfiguration(logger *logrus.Logger) (*types.Project, error) {
	fileOp := files.NewFileOp()
	u.detailDir = path.Join(u.original.App.GetAppResourcePath(), u.detail.Version)
	if u.original.App.Resource == constant.AppResourceRemote {
		if err := downloadApp(u.original.App, u.detail, nil, logger); err != nil {
			return nil, err
		}
	}
	if !fileOp.Stat(u.detailDir) {
		return nil, buserr.WithName("ErrFileNotFound", u.detailDir)
	}
	if u.original.App.IsCustomApp() || u.detail.DockerCompose == "" {
		composeContent, err := fileOp.GetContent(path.Join(u.detailDir, "docker-compose.yml"))
		if err != nil {
			return nil, err
		}
		if u.detail.DockerCompose == "" {
			err = cacheAppDetailCompose(&u.detail, composeContent)
		} else {
			// An offline package must still be usable after its template was cached.
			err = validateAppDetailCompose(composeContent)
		}
		if err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(u.detail.DockerCompose) == "" && strings.TrimSpace(u.req.DockerCompose) == "" {
		return nil, buserr.WithName("ErrFileNotFound", "docker-compose.yml")
	}

	var err error
	u.oldEnvContent, err = fileOp.GetContent(u.original.GetEnvPath())
	if err != nil {
		return nil, err
	}
	u.stageDir, err = os.MkdirTemp(u.original.GetAppPath(), "."+u.original.Name+"-upgrade-")
	if err != nil {
		return nil, err
	}
	if err = fileOp.CopyDirWithNewName(u.detailDir, u.stageDir, "."); err != nil {
		return nil, err
	}
	if err = copyUpgradeStageFile(u.original.GetPath(), u.stageDir, ".env"); err != nil {
		return nil, err
	}
	if u.original.App.Key == vllmAppKeyForUpgrade && vllm.IsGB10Version(u.original.Version) {
		for _, directory := range []string{u.original.GetPath(), u.stageDir} {
			for _, script := range []string{"start.sh", "stop.sh"} {
				scriptPath := path.Join(directory, "scripts", script)
				if !fileOp.Stat(scriptPath) {
					return nil, buserr.WithName("ErrFileNotFound", scriptPath)
				}
			}
		}
	}
	if u.original.App.Key == constant.AppOpenclaw {
		if err = copyUpgradeStageFile(u.original.GetPath(), u.stageDir, path.Join("data", "conf", "openclaw.json")); err != nil {
			return nil, err
		}
		u.openclawOriginal, err = os.ReadFile(path.Join(u.stageDir, "data/conf/openclaw.json"))
		if err != nil {
			return nil, err
		}
	}
	if u.original.App.Key == constant.AppOpenresty {
		for _, relativePath := range []string{
			nginxModuleBuildDir,
			nginxModuleModulesDir,
			path.Join(nginxModuleConfDir, nginxModuleEnabledConfDir),
		} {
			if err = copyUpgradeStageFile(u.original.GetPath(), u.stageDir, relativePath); err != nil {
				return nil, err
			}
		}
	}

	stagedInstall := u.original
	stagedInstall.Name = path.Base(u.stageDir)
	stagedInstall.Version = u.detail.Version
	stagedInstall.AppDetailId = u.req.DetailID
	if stagedInstall.App.Key == vllmAppKeyForUpgrade {
		envs, err := parseAppInstallEnv(stagedInstall.Env)
		if err != nil {
			return nil, err
		}
		image := buildVllmUpgradeImage(loadVllmImageFromEnv(stagedInstall.Env), u.original.Version, u.detail.Version)
		envs[vllmImageEnvKey] = image
		envs["DSPARK_VLLM_IMAGE"] = image
		paramBytes, marshalErr := json.Marshal(envs)
		if marshalErr != nil {
			return nil, marshalErr
		}
		stagedInstall.Env = string(paramBytes)
	}
	if err = migrateOpenclawProtocolUpgrade(&stagedInstall, u.original.Version, u.detail.Version); err != nil {
		return nil, err
	}

	u.candidate = stagedInstall
	u.candidate.Name = u.original.Name
	u.candidate.DockerCompose, err = renderUpgradeCompose(&u.candidate, u.detail, u.req.DockerCompose)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(u.candidate.DockerCompose) == "" {
		return nil, buserr.WithName("ErrFileNotFound", "docker-compose.yml")
	}

	u.envContent, err = renderUpgradeEnv(&u.candidate, u.oldEnvContent, u.detail.Params)
	if err != nil {
		return nil, err
	}
	if err = writeUpgradeFile(path.Join(u.stageDir, ".env"), u.envContent, constant.FilePerm); err != nil {
		return nil, err
	}
	if err = writeUpgradeFile(path.Join(u.stageDir, "docker-compose.yml"), []byte(u.candidate.DockerCompose), constant.FilePerm); err != nil {
		return nil, err
	}
	return docker.GetComposeProject(u.original.Name, u.stageDir, []byte(u.candidate.DockerCompose), u.envContent, false)
}

func (u *appUpgradeContext) prepare(t *task.Task) error {
	project, err := u.stageUpgradeConfiguration(t.Logger)
	if err != nil {
		return err
	}
	hasBuild := false
	for _, service := range project.Services {
		if service.Image == "" && service.Build == nil {
			return fmt.Errorf("compose service %s has neither image nor build configuration", service.Name)
		}
		hasBuild = hasBuild || service.Build != nil
	}
	if u.req.DeleteImage {
		dockerClient, clientErr := docker.NewClient()
		if clientErr != nil {
			return clientErr
		}
		u.oldImageIDs, err = getAppImageIDsByCompose(dockerClient, u.oldEnvContent, []byte(u.oldDockerCompose))
		dockerClient.Close()
		if err != nil {
			return err
		}
	}

	images := make([]string, 0, len(project.Services))
	for _, service := range project.Services {
		if service.Image != "" {
			images = append(images, service.Image)
		}
	}
	if err = prepareUpgradeImages(t, images, u.req.PullImage); err != nil {
		return err
	}
	if u.cluster != nil {
		if err = u.prepareClusterUpgradeImage(t.TaskCtx, project); err != nil {
			return err
		}
	}
	if u.candidate.App.Key == constant.AppOpenresty {
		if err = u.prepareOpenresty(t); err != nil {
			return err
		}
		if err = verifyUpgradeImages(images); err != nil {
			return err
		}
	} else if hasBuild {
		logStr := fmt.Sprintf("%s %s", i18n.GetMsgByKey("TaskBuild"), i18n.GetMsgByKey("Image"))
		t.LogStart(logStr)
		if err = compose.BuildWithTask(path.Join(u.stageDir, "docker-compose.yml"), project.Name, t); err != nil {
			t.LogFailedWithErr(logStr, err)
			return err
		}
		t.LogSuccess(logStr)
		if err = verifyUpgradeImages(images); err != nil {
			return err
		}
	}
	if u.original.App.Resource == constant.AppResourceRemote {
		go RequestDownloadCallBack(u.detail.DownloadCallBackUrl)
	}
	if err = u.prepareFeishuUpgrade(); err != nil {
		return err
	}
	u.phase = appUpgradePrepared
	return nil
}

func (u *appUpgradeContext) prepareOpenresty(t *task.Task) error {
	fileOp := files.NewFileOp()
	detailBuildDir := path.Join(u.detailDir, nginxModuleBuildDir)
	installBuildDir := path.Join(u.stageDir, nginxModuleBuildDir)
	if !fileOp.Stat(installBuildDir) {
		if err := fileOp.CreateDir(installBuildDir, constant.DirPerm); err != nil {
			return err
		}
	}
	if err := copyAppDetailMissing(fileOp, detailBuildDir, installBuildDir); err != nil {
		return err
	}
	if err := fileOp.DeleteDir(path.Join(installBuildDir, nginxModuleTmpDir)); err != nil {
		return err
	}
	if err := fileOp.CopyDir(path.Join(detailBuildDir, nginxModuleTmpDir), installBuildDir); err != nil {
		return err
	}
	for _, fileName := range []string{"Dockerfile", "nginx.conf", "nginx.vh.default.conf"} {
		if err := fileOp.CopyFile(path.Join(detailBuildDir, fileName), installBuildDir); err != nil {
			return err
		}
	}
	if err := syncNginxModuleBuilder(detailBuildDir, installBuildDir); err != nil {
		return err
	}
	targetCatalogSource := path.Join(detailBuildDir, nginxModuleCatalogFile)
	if !fileOp.Stat(targetCatalogSource) {
		return fmt.Errorf("target OpenResty module catalog not found: %s", targetCatalogSource)
	}
	targetCatalogPath := path.Join(installBuildDir, nginxModuleCatalogPendingFile)
	if err := stageNginxModuleCatalog(targetCatalogSource, targetCatalogPath); err != nil {
		return err
	}
	stagedInstall := u.original
	stagedInstall.Name = path.Base(u.stageDir)
	stagedInstall.Version = u.candidate.Version
	stagedInstall.AppDetailId = u.candidate.AppDetailId
	stagedInstall.Env = u.candidate.Env
	stagedInstall.DockerCompose = u.candidate.DockerCompose
	return buildNginx(t, stagedInstall, targetCatalogPath)
}

func (u *appUpgradeContext) cutover(t *task.Task) error {
	if err := resetLocalModelAccountVerification(u.original); err != nil {
		return err
	}
	if u.cluster != nil {
		unlock, err := containerOperationLock.lockContext(t.TaskCtx, u.original.ContainerName)
		if err != nil {
			return err
		}
		defer unlock()
		probe, cancel := context.WithTimeout(t.TaskCtx, 15*time.Second)
		err = u.validateClusterUpgradeLayout(probe)
		cancel()
		if err != nil {
			return err
		}
		if err := t.TaskCtx.Err(); err != nil {
			return err
		}
	}
	useGB10Lifecycle := u.original.App.Key == vllmAppKeyForUpgrade && vllm.IsGB10Version(u.original.Version)
	if u.redisPrimary == nil {
		u.stopAttempted = true
	}
	t.LogStart(i18n.GetMsgByKey("UpgradeStop"))
	var stopErr error
	if u.redisPrimary != nil {
		stopErr = u.stopRedisUpgradePrimary(t.TaskCtx)
	} else if useGB10Lifecycle {
		stopErr = runScript(t, &u.original, "stop")
	} else {
		out, err := compose.Stop(u.original.GetComposePath(), u.clusterProject)
		stopErr = err
		if err != nil && out != "" {
			stopErr = fmt.Errorf("%s: %w", out, err)
		}
	}
	if stopErr != nil {
		t.LogFailedWithErr(i18n.GetMsgByKey("UpgradeStop"), stopErr)
		return stopErr
	}
	t.LogSuccess(i18n.GetMsgByKey("UpgradeStop"))
	u.phase = appUpgradeStopped
	if err := u.checkFeishuUpgradeSource(); err != nil {
		return err
	}

	var err error
	if u.original.App.Key == constant.AppOpenresty {
		u.snapshot, err = createOpenrestyUpgradeSnapshot(u.original.GetPath())
	} else {
		snapshotPaths := []string{".env", "docker-compose.yml", "scripts"}
		if u.original.App.Key == constant.AppOpenclaw {
			snapshotPaths = append(snapshotPaths, path.Join("data", "conf", "openclaw.json"))
		}
		u.snapshot, err = createUpgradeFileSnapshot(u.original.GetPath(), snapshotPaths)
	}
	if err != nil {
		return err
	}

	if u.req.Backup {
		if err = u.backup(t); err != nil {
			return err
		}
		u.phase = appUpgradeBackedUp
	} else {
		t.Log(i18n.GetMsgByKey("UpgradeBackupDisabled"))
	}

	u.downAttempted = true
	if u.redisPrimary != nil {
		u.redisStopUnconfirmed = true
		if err := u.removeStoppedRedisUpgradePrimary(t.TaskCtx); err != nil {
			return err
		}
		u.redisStopUnconfirmed = false
	} else if !useGB10Lifecycle {
		if out, downErr := compose.Down(u.original.GetComposePath(), u.clusterProject); downErr != nil {
			if out != "" {
				downErr = fmt.Errorf("%s: %w", out, downErr)
			}
			return downErr
		}
	}
	u.phase = appUpgradeDown

	if u.cluster != nil {
		if err := t.TaskCtx.Err(); err != nil {
			return err
		}
		if u.redisPrimary == nil {
			if err := u.markClusterUpgradeRecovery(); err != nil {
				return err
			}
		}
	}
	u.phase = appUpgradeMutated
	if err = u.applyStagedFiles(); err != nil {
		return err
	}
	if err = writeUpgradeFile(u.original.GetEnvPath(), u.envContent, constant.FilePerm); err != nil {
		return err
	}
	if err = runScript(t, &u.candidate, "upgrade"); err != nil {
		return err
	}
	if err = writeUpgradeFile(u.original.GetComposePath(), []byte(u.candidate.DockerCompose), constant.FilePerm); err != nil {
		return err
	}
	if u.cluster != nil {
		if err := t.TaskCtx.Err(); err != nil {
			return err
		}
	}

	logStr := fmt.Sprintf("%s %s", i18n.GetMsgByKey("Run"), i18n.GetMsgByKey("App"))
	t.LogStart(logStr)
	var startErr error
	if useGB10Lifecycle {
		startErr = runScript(t, &u.candidate, "start")
	} else {
		start := compose.UpWithoutBuild
		if u.clusterImageNoPull {
			start = compose.UpWithLocalImage
		}
		out, err := start(u.original.GetComposePath(), u.clusterProject)
		startErr = err
		if err != nil && out != "" {
			startErr = fmt.Errorf("%s: %w", out, err)
		}
	}
	if startErr != nil {
		t.LogFailedWithErr(logStr, startErr)
		return startErr
	}
	t.LogSuccess(logStr)
	u.phase = appUpgradeStarted

	if u.cluster != nil {
		if err := u.waitForClusterUpgradeTarget(t.TaskCtx); err != nil {
			return err
		}
	}
	containerNames, discoverErr := discoverUpgradeContainerNames(u.candidate, u.envContent)
	if discoverErr != nil {
		t.Logf("WARNING: discover upgraded application containers failed: %v", discoverErr)
	} else if len(containerNames) > 0 {
		u.candidate.ContainerName = strings.Join(containerNames, ",")
	} else {
		t.Log("WARNING: no containers found for the upgraded application")
	}
	if err = u.verifyFeishuUpgrade(t); err != nil {
		return err
	}
	u.candidate.Status = constant.StatusRunning
	u.candidate.Message = ""

	if u.candidate.App.Key == constant.AppOpenresty {
		liveCatalogPath := path.Join(u.candidate.GetPath(), nginxModuleBuildDir, nginxModuleCatalogPendingFile)
		if err = commitStaticNginxModuleBuilds(u.candidate, liveCatalogPath, t); err != nil {
			return err
		}
		activeCatalogPath := path.Join(u.candidate.GetPath(), nginxModuleBuildDir, nginxModuleCatalogFile)
		if err = activateNginxModuleCatalogAndCommit(liveCatalogPath, activeCatalogPath, func() error {
			return AppVersionUnavailableError(appInstallRepo.SaveUpgrade(context.Background(), &u.candidate))
		}); err != nil {
			return err
		}
		// Upgrades deliberately keep the user's nginx.conf, so corrected gzip
		// defaults shipped with a new version would never reach existing
		// installations. Rewrite only an untouched factory configuration, and
		// never fail the upgrade over it.
		if gzipErr := upgradeStockNginxGzipConfig(u.candidate); gzipErr != nil {
			t.Logf("WARNING: update stock gzip configuration failed, keeping the current one: %v", gzipErr)
		}
	} else if err = appInstallRepo.SaveUpgrade(context.Background(), &u.candidate); err != nil {
		return AppVersionUnavailableError(err)
	}
	if u.cluster != nil {
		if err := os.Remove(path.Join(u.original.GetPath(), clusterUpgradeRecoveryMarker)); err != nil {
			return err
		}
	}
	if discoverErr == nil && len(containerNames) > 0 {
		if syncErr := syncAppInstallStatus(&u.candidate, true); syncErr != nil {
			t.Logf("WARNING: sync upgraded application status failed: %v", syncErr)
		}
	}
	u.phase = appUpgradeCommitted
	u.deleteOldImages(t)
	return nil
}

func (u *appUpgradeContext) backup(t *task.Task) error {
	fileName := fmt.Sprintf("upgrade_backup_%s_%s.tar.gz", u.original.Name, time.Now().Format(constant.DateTimeSlimLayout)+common.RandStrAndNum(5))
	record, err := backupAppWithParentTask(&u.original, t, fileName)
	if err != nil {
		return buserr.WithNameAndErr("ErrAppBackup", u.original.Name, err)
	}
	u.backupFile = path.Join(global.Dir.LocalBackupDir, record.FileDir, record.FileName)
	info, err := os.Stat(u.backupFile)
	if err != nil || info.Size() == 0 || record.Status != constant.StatusSuccess {
		if err == nil {
			err = errors.New("backup archive is empty or incomplete")
		}
		markBackupFailed(record.ID, err)
		return buserr.WithNameAndErr("ErrAppBackup", u.original.Name, err)
	}

	backupRecordService := NewIBackupRecordService()
	backups, _ := backupRecordService.ListAppRecords(u.original.App.Key, u.original.Name, "upgrade_backup")
	if len(backups) > 3 {
		deleteIDs := make([]uint, 0, len(backups)-3)
		for _, backup := range backups[:len(backups)-3] {
			deleteIDs = append(deleteIDs, backup.ID)
		}
		_ = backupRecordService.BatchDeleteRecord(deleteIDs)
	}
	return nil
}

func (u *appUpgradeContext) applyStagedFiles() error {
	fileOp := files.NewFileOp()
	if err := copyAppDetailMissingTracked(fileOp, u.detailDir, u.original.GetPath(), &u.createdPaths); err != nil {
		return err
	}
	if err := replaceUpgradePath(u.stageDir, u.original.GetPath(), "scripts"); err != nil {
		return err
	}
	if u.original.App.Key == constant.AppOpenclaw {
		if err := replaceUpgradePath(u.stageDir, u.original.GetPath(), path.Join("data", "conf", "openclaw.json")); err != nil {
			return err
		}
	}
	if u.original.App.Key == constant.AppOpenresty {
		for _, relativePath := range []string{
			nginxModuleBuildDir,
			nginxModuleModulesDir,
			path.Join(nginxModuleConfDir, nginxModuleEnabledConfDir),
		} {
			if err := replaceUpgradePath(u.stageDir, u.original.GetPath(), relativePath); err != nil {
				return err
			}
		}
	}
	return nil
}

func (u *appUpgradeContext) rollback(t *task.Task) (rollbackErr error) {
	if !u.stopAttempted {
		return nil
	}
	logStr := i18n.GetWithName("AppRecover", u.original.Name)
	t.LogStart(logStr)
	defer func() {
		if rollbackErr != nil {
			t.LogFailedWithErr(logStr, rollbackErr)
		} else {
			t.LogSuccess(logStr)
		}
	}()
	if u.redisStopUnconfirmed {
		return buserr.New("ErrClusterUpgradeRecoveryRequired")
	}
	if u.cluster != nil && u.phase >= appUpgradeMutated {
		if u.redisPrimary != nil {
			return errors.Join(buserr.New("ErrClusterUpgradeRecoveryRequired"), u.stopFailedRedisUpgradeTarget())
		}
		_, err := compose.Stop(u.original.GetComposePath(), u.clusterProject)
		return errors.Join(buserr.New("ErrClusterUpgradeRecoveryRequired"), err)
	}
	if u.original.App.Key == vllmAppKeyForUpgrade && vllm.IsGB10Version(u.original.Version) {
		return u.rollbackVllmGB10(t)
	}
	if !u.downAttempted {
		if out, err := compose.Operate(u.original.GetComposePath(), "start", u.clusterProject); err != nil {
			if out != "" {
				err = fmt.Errorf("%s: %w", out, err)
			}
			return err
		}
		return u.finishPreMutationRollback()
	}
	if u.phase < appUpgradeMutated {
		if out, err := compose.UpWithoutBuild(u.original.GetComposePath(), u.clusterProject); err != nil {
			if out != "" {
				err = fmt.Errorf("%s: %w", out, err)
			}
			return err
		}
		return u.finishPreMutationRollback()
	}

	if out, err := compose.Down(u.original.GetComposePath()); err != nil {
		if out != "" {
			err = fmt.Errorf("%s: %w", out, err)
		}
		if u.feishuOriginal != nil {
			return err
		}
		rollbackErr = err
	}
	if u.feishuOriginal != nil {
		if u.backupFile == "" {
			return buserr.New("ErrFeishuUpgradeBackup")
		}
		if err := u.restoreManagedFiles(); err != nil {
			return err
		}
		if err := handleAppRecover(&u.original, t, u.backupFile, true, "", "", false); err != nil {
			return err
		}
		if err := pinFeishuRollbackImage(u.original.GetComposePath(), u.feishuOldImage); err != nil {
			return err
		}
		restoredCompose, err := os.ReadFile(u.original.GetComposePath())
		if err != nil {
			return err
		}
		u.original.DockerCompose = string(restoredCompose)
		if _, err := compose.UpWithoutBuild(u.original.GetComposePath()); err != nil {
			return err
		}
		return u.finishRollback()
	}
	if u.backupFile != "" {
		_ = u.restoreManagedFiles()
		if err := handleAppRecover(&u.original, t, u.backupFile, true, "", ""); err != nil {
			_, _ = compose.UpWithoutBuild(u.original.GetComposePath())
			return errors.Join(rollbackErr, err)
		}
	} else {
		if err := u.restoreManagedFiles(); err != nil {
			return errors.Join(rollbackErr, err)
		}
		if out, err := compose.UpWithoutBuild(u.original.GetComposePath()); err != nil {
			if out != "" {
				err = fmt.Errorf("%s: %w", out, err)
			}
			return errors.Join(rollbackErr, err)
		}
	}
	return errors.Join(rollbackErr, u.finishRollback())
}

func (u *appUpgradeContext) finishPreMutationRollback() error {
	if err := u.finishRollback(); err != nil {
		return err
	}
	if u.redisPrimary != nil {
		return os.Remove(path.Join(u.original.GetPath(), clusterUpgradeRecoveryMarker))
	}
	return nil
}

func (u *appUpgradeContext) rollbackVllmGB10(t *task.Task) error {
	current := u.original
	if u.phase >= appUpgradeMutated {
		current = u.candidate
	}
	stopErr := runScript(t, &current, "stop")
	if u.phase >= appUpgradeMutated {
		if err := u.restoreManagedFiles(); err != nil {
			return errors.Join(stopErr, err)
		}
		if u.backupFile != "" {
			if err := handleAppRecover(&u.original, t, u.backupFile, true, "", "", false); err != nil {
				return errors.Join(stopErr, err)
			}
		}
	}
	if err := runScript(t, &u.original, "start"); err != nil {
		return errors.Join(stopErr, err)
	}
	if stopErr != nil {
		return stopErr
	}
	return u.finishRollback()
}

func (u *appUpgradeContext) finishRollback() error {
	if u.feishuOriginal != nil {
		if err := waitOpenclawReady(u.original.ContainerName); err != nil {
			return err
		}
	}
	restored := u.original
	if err := appInstallRepo.Save(context.Background(), &restored); err != nil {
		return err
	}
	return nil
}

func (u *appUpgradeContext) restoreManagedFiles() error {
	var restoreErr error
	if u.snapshot != nil {
		restoreErr = u.snapshot.Restore()
	}
	for index := len(u.createdPaths) - 1; index >= 0; index-- {
		if err := os.RemoveAll(u.createdPaths[index]); err != nil {
			restoreErr = errors.Join(restoreErr, err)
		}
	}
	return restoreErr
}

func (u *appUpgradeContext) deleteOldImages(t *task.Task) {
	if !u.req.DeleteImage {
		return
	}
	excludeImages, err := docker.GetImagesFromDockerCompose(u.envContent, []byte(u.candidate.DockerCompose))
	if err != nil {
		t.LogFailedWithErr(i18n.GetMsgByKey("TaskDelete")+i18n.GetMsgByKey("Image"), err)
		return
	}
	dockerClient, err := docker.NewClient()
	if err != nil {
		t.LogFailedWithErr(i18n.GetMsgByKey("TaskDelete")+i18n.GetMsgByKey("Image"), err)
		return
	}
	defer dockerClient.Close()
	if err = deleteAppImagesByIDs(t, dockerClient, u.oldImageIDs, excludeImages); err != nil {
		t.LogFailedWithErr(i18n.GetMsgByKey("TaskDelete")+i18n.GetMsgByKey("Image"), err)
	}
}

func (u *appUpgradeContext) cleanup() {
	if u.feishuLockPath != "" {
		feishuSwitches.Delete(u.feishuLockPath)
	}
	if u.rollbackErr != nil && (u.feishuOriginal != nil ||
		(u.original.App.Key == vllmAppKeyForUpgrade && vllm.IsGB10Version(u.original.Version))) {
		return
	}
	if u.snapshot != nil {
		u.snapshot.Cleanup()
	}
	if u.stageDir != "" {
		_ = os.RemoveAll(u.stageDir)
	}
}

type upgradeImageClient interface {
	PullImageWithProcess(*task.Task, string) error
	ImageExists(string) (bool, error)
	Close()
}

func prepareUpgradeImages(t *task.Task, images []string, pull bool) error {
	dockerClient, err := docker.NewClient()
	if err != nil {
		return err
	}
	return prepareUpgradeImagesWithClient(t, dockerClient, images, pull)
}

func prepareUpgradeImagesWithClient(t *task.Task, dockerClient upgradeImageClient, images []string, pull bool) error {
	defer dockerClient.Close()
	seen := make(map[string]struct{}, len(images))
	for _, image := range images {
		image = strings.TrimSpace(image)
		if image == "" {
			continue
		}
		if _, ok := seen[image]; ok {
			continue
		}
		seen[image] = struct{}{}
		if pull {
			if t != nil {
				t.Log(i18n.GetWithName("PullImageStart", image))
			}
			if pullErr := dockerClient.PullImageWithProcess(t, image); pullErr != nil {
				if exists, _ := dockerClient.ImageExists(image); exists {
					if t != nil {
						t.Log(i18n.GetMsgByKey("UseExistImage"))
					}
					continue
				}
				return buserr.WithNameAndErr("ErrDockerPullImage", "", pullErr)
			}
		}
		exists, inspectErr := dockerClient.ImageExists(image)
		if inspectErr != nil || !exists {
			return buserr.WithNameAndErr("ErrDockerPullImage", "", fmt.Errorf("image %s is not available locally: %v", image, inspectErr))
		}
		if pull && t != nil {
			t.LogSuccess(i18n.GetMsgByKey("PullImage"))
		}
	}
	return nil
}

func verifyUpgradeImages(images []string) error {
	dockerClient, err := docker.NewClient()
	if err != nil {
		return err
	}
	defer dockerClient.Close()
	for _, image := range images {
		exists, inspectErr := dockerClient.ImageExists(image)
		if inspectErr != nil || !exists {
			return buserr.WithNameAndErr("ErrDockerPullImage", "", fmt.Errorf("image %s is not available locally: %v", image, inspectErr))
		}
	}
	return nil
}

func renderUpgradeEnv(install *model.AppInstall, original []byte, formJSON string) ([]byte, error) {
	originalEnv := make(map[string]string)
	if len(original) > 0 {
		var err error
		originalEnv, err = godotenv.UnmarshalBytes(original)
		if err != nil {
			return nil, err
		}
	}
	params := make(map[string]string, len(originalEnv))
	maps.Copy(params, originalEnv)
	envs, err := parseAppInstallEnv(install.Env)
	if err != nil {
		return nil, err
	}
	MergeAppEnvironment(envs, params)
	if params["PANEL_REDIS_HOST"] != "" && params["PANEL_REDIS_HOST_NAME"] == "" {
		// Keep explicit values from the live .env when upgrading an older installation.
		redis := make(map[string]interface{})
		for _, key := range []string{"PANEL_REDIS_HOST", "PANEL_REDIS_PORT", "PANEL_REDIS_ROOT_PASSWORD"} {
			if value, ok := originalEnv[key]; ok {
				redis[key] = value
			} else if value, ok := params[key]; ok {
				redis[key] = value
			}
		}
		if err := resolveRedisParams(redis, formJSON, true); err != nil {
			return nil, err
		}
		maps.Copy(envs, redis)
		MergeAppEnvironment(redis, params)
		content, err := json.Marshal(envs)
		if err != nil {
			return nil, err
		}
		install.Env = string(content)
	}
	if install.App.Key == "openlist" {
		// The upgrade script updates this too late for the pre-pull phase.
		image := "openlistteam/openlist:v" + strings.TrimPrefix(install.Version, "v")
		if preInstalled := params["PRE_INSTALLED"]; preInstalled != "" {
			image += "-" + preInstalled
		}
		params["OPENLIST_IMAGE"] = image
		envs["OPENLIST_IMAGE"] = image
		content, err := json.Marshal(envs)
		if err != nil {
			return nil, err
		}
		install.Env = string(content)
	}
	if install.App.Key == constant.AppOpenresty {
		for _, key := range []string{"CONTAINER_PACKAGE_URL", "RESTY_ADD_PACKAGE_BUILDDEPS", "RESTY_CONFIG_OPTIONS_MORE"} {
			if value, ok := originalEnv[key]; ok {
				params[key] = value
			}
		}
		if websiteDir := strings.TrimSpace(originalEnv["WEBSITE_DIR"]); websiteDir != "" {
			params["WEBSITE_DIR"] = websiteDir
		}
		websiteDir := strings.TrimSpace(params["WEBSITE_DIR"])
		if websiteDir == "" {
			websiteDir = NewISettingService().GetWebsiteDir()
		}
		if !path.IsAbs(websiteDir) {
			websiteDir = path.Join(global.Dir.DataDir, websiteDir)
		}
		params["WEBSITE_DIR"] = websiteDir
		envs["WEBSITE_DIR"] = websiteDir
		content, marshalErr := json.Marshal(envs)
		if marshalErr != nil {
			return nil, marshalErr
		}
		install.Env = string(content)
	}
	content, err := env.MarshalWithOrder(params, nil)
	if err != nil {
		return nil, err
	}
	return []byte(content), nil
}

func renderUpgradeCompose(install *model.AppInstall, detail model.AppDetail, customCompose string) (string, error) {
	if customCompose != "" {
		install.DockerCompose = customCompose
	}
	if customCompose != "" || install.App.Key == vllmAppKeyForUpgrade {
		if err := repairLegacyComposePrimary(install); err != nil {
			return "", err
		}
		return install.DockerCompose, nil
	}
	return getUpgradeCompose(install, detail)
}

func writeUpgradeFile(filePath string, content []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(path.Dir(filePath), "."+path.Base(filePath)+".*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err = tmp.Chmod(mode); err == nil {
		_, err = tmp.Write(content)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmpPath, filePath)
}

func copyUpgradeStageFile(sourceRoot, targetRoot, relativePath string) error {
	source := path.Join(sourceRoot, relativePath)
	if _, err := os.Stat(source); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	target := path.Join(targetRoot, relativePath)
	_ = os.RemoveAll(target)
	return copyOpenrestyUpgradeSnapshotEntry(source, target)
}

func replaceUpgradePath(sourceRoot, targetRoot, relativePath string) error {
	source := path.Join(sourceRoot, relativePath)
	if _, err := os.Stat(source); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	target := path.Join(targetRoot, relativePath)
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	return copyOpenrestyUpgradeSnapshotEntry(source, target)
}

func createUpgradeFileSnapshot(installPath string, paths []string) (*upgradeFileSnapshot, error) {
	backupPath, err := os.MkdirTemp("", "1panel-app-upgrade-*")
	if err != nil {
		return nil, err
	}
	snapshot := &upgradeFileSnapshot{
		installPath: installPath,
		backupPath:  backupPath,
		paths:       paths,
		existing:    make(map[string]bool, len(paths)),
	}
	for _, relativePath := range paths {
		source := path.Join(installPath, relativePath)
		if _, err = os.Stat(source); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			snapshot.Cleanup()
			return nil, err
		}
		snapshot.existing[relativePath] = true
		if err = copyOpenrestyUpgradeSnapshotEntry(source, path.Join(backupPath, relativePath)); err != nil {
			snapshot.Cleanup()
			return nil, err
		}
	}
	return snapshot, nil
}

func (s *upgradeFileSnapshot) Restore() error {
	for _, relativePath := range s.paths {
		target := path.Join(s.installPath, relativePath)
		if err := os.RemoveAll(target); err != nil {
			return err
		}
		if !s.existing[relativePath] {
			continue
		}
		if err := copyOpenrestyUpgradeSnapshotEntry(path.Join(s.backupPath, relativePath), target); err != nil {
			return err
		}
	}
	return nil
}

func (s *upgradeFileSnapshot) Cleanup() {
	if s != nil && s.backupPath != "" {
		_ = os.RemoveAll(s.backupPath)
	}
}

func discoverUpgradeContainerNames(install model.AppInstall, envContent []byte) ([]string, error) {
	project, err := docker.GetComposeProject(install.Name, install.GetPath(), []byte(install.DockerCompose), envContent, false)
	if err != nil {
		return nil, err
	}
	expectedServices := make(map[string]struct{})
	for _, service := range project.Services {
		if !skipCheckStatus(service) {
			expectedServices[service.Name] = struct{}{}
		}
	}
	if len(expectedServices) == 0 {
		return strings.Split(install.ContainerName, ","), nil
	}
	client, err := docker.NewDockerClient()
	if err != nil {
		return nil, err
	}
	defer client.Close()
	containers, err := client.ContainerList(context.Background(), container.ListOptions{
		All:     true,
		Filters: filters.NewArgs(filters.Arg("label", composeWorkdirLabel+"="+install.GetPath())),
	})
	if err != nil {
		return nil, err
	}
	containerNames := make([]string, 0, len(containers))
	for _, item := range containers {
		if _, ok := expectedServices[item.Labels[composeServiceLabel]]; ok && len(item.Names) > 0 {
			containerNames = append(containerNames, strings.TrimPrefix(item.Names[0], "/"))
		}
	}
	sort.Strings(containerNames)
	return containerNames, nil
}
