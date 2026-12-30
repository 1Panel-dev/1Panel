package service

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/dto/response"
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
	"github.com/1Panel-dev/1Panel/agent/utils/nginx"
	"github.com/docker/docker/api/types/container"
	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/pkg/errors"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
)

type AppInstallService struct {
}

type IAppInstallService interface {
	Page(req request.AppInstalledSearch) (int64, []response.AppInstallDTO, error)
	PageWithContext(ctx context.Context, req request.AppInstalledSearch) (int64, []response.AppInstallDTO, error)
	CheckExist(req request.AppInstalledInfo) (*response.AppInstalledCheck, error)
	LoadPort(req dto.OperationWithNameAndType) (int64, error)
	LoadConnInfo(req dto.OperationWithNameAndType) (response.DatabaseConn, error)
	SearchForWebsite(req request.AppInstalledSearch) ([]response.AppInstallDTO, error)
	Operate(req request.AppInstalledOperate) error
	Update(req request.AppInstalledUpdate) error
	SyncAll(systemInit bool) error
	GetServices(key string) ([]response.AppService, error)
	GetUpdateVersions(req request.AppUpdateVersion) ([]dto.AppVersion, error)
	GetParams(id uint) (*response.AppConfig, error)
	GetUpgradePreview(id uint) (*response.AppConfig, error)
	ChangeAppPort(req request.PortUpdate) error
	GetDefaultConfigByKey(key, name string) (string, error)
	DeleteCheck(installId uint) ([]dto.AppResource, error)

	UpdateAppConfig(req request.AppConfigUpdate) error
	GetInstallList() ([]dto.AppInstallInfo, error)
	GetAppInstallInfo(appInstallID uint) (*response.AppInstallInfo, error)
	UpdateSort(req request.AppInstallSort) error
}

func NewIAppInstalledService() IAppInstallService {
	return &AppInstallService{}
}

func (a *AppInstallService) GetInstallList() ([]dto.AppInstallInfo, error) {
	var datas []dto.AppInstallInfo
	appInstalls, err := appInstallRepo.ListBy(context.Background())
	if err != nil {
		return nil, err
	}
	for _, install := range appInstalls {
		datas = append(datas, dto.AppInstallInfo{ID: install.ID, Key: install.App.Key, Name: install.Name})
	}
	return datas, nil
}

func (a *AppInstallService) Page(req request.AppInstalledSearch) (int64, []response.AppInstallDTO, error) {
	return a.PageWithContext(context.Background(), req)
}

func queryAppInstalls(ctx context.Context, req request.AppInstalledSearch) (int64, []model.AppInstall, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	var opts []repo.DBOption
	opts = append(opts, repo.WithOrderRuleBy("favorite", "descending"))
	opts = append(opts, repo.WithOrderRuleBy("sort_order", "ascending"))
	if req.AppStore || req.Update {
		clusterKeys := constant.ClusterAppKeys()
		excluded := appRepo.WithKeyIn(clusterKeys)
		if req.AppStore {
			excluded = appRepo.WithKeyOrTypeIn(clusterKeys, []string{
				constant.RuntimePHP, constant.RuntimeNode, constant.RuntimeJava,
				constant.RuntimeGo, constant.RuntimePython, constant.RuntimeDotNet,
			})
		}
		appIDs, err := appRepo.GetIDs(ctx, excluded)
		if err != nil {
			return 0, nil, err
		}
		if len(appIDs) > 0 {
			opts = append(opts, appInstallRepo.WithAppIdsNotIn(appIDs))
		}
	}

	if req.Name != "" {
		opts = append(opts, repo.WithByLikeName(req.Name))
	}

	if len(req.Tags) != 0 {
		tags, err := tagRepo.GetByKeys(req.Tags)
		if err != nil {
			return 0, nil, err
		}
		var tagIds []uint
		for _, t := range tags {
			tagIds = append(tagIds, t.ID)
		}
		appTags, err := appTagRepo.GetByTagIds(tagIds)
		if err != nil {
			return 0, nil, err
		}
		var appIds []uint
		for _, t := range appTags {
			appIds = append(appIds, t.AppId)
		}

		opts = append(opts, appInstallRepo.WithAppIdsIn(appIds))
	}

	if req.Update {
		installs, err := appInstallRepo.ListBy(ctx, opts...)
		return int64(len(installs)), installs, err
	}
	return appInstallRepo.PageWithContext(ctx, req.Page, req.PageSize, opts...)
}

// Startup alerts need only the upgrade count, without Docker sync or Compose rendering.
func countUpgradableApps() (int, error) {
	_, installs, err := queryAppInstalls(context.Background(), request.AppInstalledSearch{AppStore: true, Update: true})
	if err != nil {
		return 0, err
	}
	total := 0
	for _, installed := range installs {
		if ignoreUpdate(installed) || !supportsAppUpdates(installed) {
			continue
		}
		available, _, err := checkAppUpgrade(installed)
		if err != nil {
			return 0, err
		}
		if available {
			total++
		}
	}
	return total, nil
}

func (a *AppInstallService) PageWithContext(ctx context.Context, req request.AppInstalledSearch) (int64, []response.AppInstallDTO, error) {
	total, installs, err := queryAppInstalls(ctx, req)
	if err != nil {
		return 0, nil, err
	}

	if req.AppStore && req.SyncDatabases && req.Sync && !req.Update {
		if err := repo.RegisterPgvectorDatabases(global.DB.WithContext(ctx)); err != nil {
			return 0, nil, err
		}
	}
	installDTOs, err := handleInstalledWithContext(ctx, installs, req.Update, req.Sync, req.CheckUpdate)
	if err != nil {
		return 0, nil, err
	}
	if req.Update {
		total = int64(len(installDTOs))
	}
	return total, installDTOs, nil
}

func (a *AppInstallService) CheckExist(req request.AppInstalledInfo) (*response.AppInstalledCheck, error) {
	res := &response.AppInstalledCheck{
		IsExist: false,
	}

	app, err := appRepo.GetFirst(appRepo.WithKey(req.Key))
	if err != nil {
		return res, nil
	}
	res.App = app.Name

	var appInstall model.AppInstall
	if len(req.Name) == 0 {
		appInstall, _ = appInstallRepo.GetFirst(appInstallRepo.WithAppId(app.ID))
	} else {
		appInstall, _ = appInstallRepo.GetFirst(appInstallRepo.WithAppId(app.ID), repo.WithByName(req.Name))
	}

	if reflect.DeepEqual(appInstall, model.AppInstall{}) {
		return res, nil
	}
	if err = syncAppInstallStatus(&appInstall, false); err != nil {
		return nil, err
	}

	res.ContainerName = appInstall.ContainerName
	res.ModelAccountBaseURLType = appInstall.ModelAccountBaseURLType
	res.ModelAccountBaseURL = appInstall.ModelAccountBaseURL
	if app.Key == "ollama" {
		res.ModelAccountBaseURLType, res.ModelAccountBaseURL, err = loadOllamaModelAccountAddress(appInstall)
		if err != nil {
			return nil, err
		}
	}
	res.Name = appInstall.Name
	res.Version = appInstall.Version
	res.CreatedAt = appInstall.CreatedAt
	res.Status = appInstall.Status
	res.TaskID = appInstall.TaskID
	res.AppInstallID = appInstall.ID
	res.IsExist = true
	res.InstallPath = path.Join(global.Dir.AppInstallDir, appInstall.App.Key, appInstall.Name)
	res.HttpPort = appInstall.HttpPort
	res.HttpsPort = appInstall.HttpsPort

	if appInstall.App.Key == "openresty" {
		websiteDir, _ := settingRepo.GetValueByKey("WEBSITE_DIR")
		res.WebsiteDir = websiteDir
	}

	return res, nil
}

func (a *AppInstallService) LoadPort(req dto.OperationWithNameAndType) (int64, error) {
	app, err := appInstallRepo.LoadBaseInfo(req.Type, req.Name)
	if err != nil {
		return int64(0), nil
	}
	return app.Port, nil
}

func (a *AppInstallService) LoadConnInfo(req dto.OperationWithNameAndType) (response.DatabaseConn, error) {
	var data response.DatabaseConn
	app, err := appInstallRepo.LoadBaseInfo(req.Type, req.Name)
	if err != nil {
		return data, nil
	}
	data.Status = app.Status
	data.Username = app.UserName
	data.Password = app.Password
	data.ServiceName = app.ServiceName
	data.Port = app.Port
	data.ContainerName = app.ContainerName
	return data, nil
}

func (a *AppInstallService) SearchForWebsite(req request.AppInstalledSearch) ([]response.AppInstallDTO, error) {
	var (
		installs []model.AppInstall
		err      error
		opts     []repo.DBOption
	)
	if req.Type != "" {
		if req.Type == "proxy" {
			phpApps, _ := appRepo.GetBy(appRepo.WithType("php"))
			var ids []uint
			for _, app := range phpApps {
				ids = append(ids, app.ID)
			}
			runtimeApps, _ := appRepo.GetBy(appRepo.WithType("runtime"))
			for _, app := range runtimeApps {
				ids = append(ids, app.ID)
			}
			opts = append(opts, appInstallRepo.WithAppIdsNotIn(ids))
		} else {
			apps, err := appRepo.GetBy(appRepo.WithType(req.Type))
			if err != nil {
				return nil, err
			}
			var ids []uint
			for _, app := range apps {
				ids = append(ids, app.ID)
			}
			if req.Unused {
				opts = append(opts, appInstallRepo.WithIdNotInWebsite())
			}
			opts = append(opts, appInstallRepo.WithAppIdsIn(ids))
		}
		installs, err = appInstallRepo.ListBy(context.Background(), opts...)
		if err != nil {
			return nil, err
		}
	} else {
		installs, err = appInstallRepo.ListBy(context.Background())
		if err != nil {
			return nil, err
		}
	}

	return handleInstalled(installs, false, true, false)
}

func (a *AppInstallService) Operate(req request.AppInstalledOperate) error {
	install, err := appInstallRepo.GetFirstByCtx(context.Background(), repo.WithByID(req.InstallId))
	if err != nil {
		return err
	}
	if req.Operate == constant.Upgrade && constant.IsClusterApp(install.App.Key) {
		return buserr.New("ErrClusterAppOnly")
	}
	var unlockClusterOperation func()
	if constant.IsClusterApp(install.App.Key) {
		switch req.Operate {
		case constant.Start, constant.Stop, constant.Restart, constant.Rebuild, constant.Delete:
			unlock, err := LockAppOperation(install.ID)
			if err != nil {
				return err
			}
			unlockClusterOperation = unlock
			defer func() {
				if unlockClusterOperation != nil {
					unlockClusterOperation()
				}
			}()
			if err := GuardClusterRestore(install); err != nil {
				return err
			}
			if req.Operate == constant.Start || req.Operate == constant.Restart || req.Operate == constant.Rebuild {
				if err := guardClusterStart(install); err != nil {
					return err
				}
			}
		}
	}
	if install.App.Key == "ollama" || install.App.Key == "vllm" {
		if req.Operate != constant.Upgrade {
			if _, loaded := appUpgradeLocks.LoadOrStore(install.ID, struct{}{}); loaded {
				return buserr.New("TaskIsExecuting")
			}
			defer appUpgradeLocks.Delete(install.ID)
		}
		operationTask, err := taskRepo.GetExecutingTask(task.TaskScopeApp, install.ID)
		if err != nil {
			return err
		}
		if operationTask.ID != "" && req.Operate != constant.Sync {
			return buserr.New("TaskIsExecuting")
		}
	}
	if install.Status == constant.StatusRestarting && (req.Operate == constant.Stop || req.Operate == constant.Delete) && !req.ForceDelete {
		count, err := taskRepo.CountExecutingTask(repo.WithByType(task.TaskScopeApp), taskRepo.WithResourceID(install.ID), taskRepo.WithOperate(task.TaskRestart))
		if err != nil {
			return err
		}
		if count > 0 {
			return buserr.New("TaskIsExecuting")
		}
	}
	if !req.ForceDelete && !files.NewFileOp().Stat(install.GetPath()) {
		return buserr.New("ErrInstallDirNotFound")
	}
	if req.TrackClusterLifecycle {
		if unlockClusterOperation == nil {
			return buserr.New("ErrInvalidParams")
		}
		if err := operateTrackedClusterLifecycle(install, req, unlockClusterOperation); err != nil {
			return err
		}
		unlockClusterOperation = nil
		return nil
	}
	if (req.UseLifecycleScripts || install.App.Key == "ollama" || install.App.Key == "vllm") && (req.Operate == constant.Start || req.Operate == constant.Stop || req.Operate == constant.Restart) {
		return operateAppTask(install, req, nil)
	}
	switch req.Operate {
	case constant.Rebuild:
		return rebuildApp(install, req.TaskID, nil, nil)
	case constant.Start, constant.Stop, constant.Restart:
		return applyAppLifecycle(install, req.Operate)
	case constant.Delete:
		deleteReq := request.AppInstallDelete{
			Install:             install,
			DeleteBackup:        req.DeleteBackup,
			ForceDelete:         req.ForceDelete,
			DeleteDB:            req.DeleteDB,
			DeleteImage:         req.DeleteImage,
			TaskID:              req.TaskID,
			UseLifecycleScripts: req.UseLifecycleScripts,
		}
		return deleteAppInstall(deleteReq)
	case constant.Sync:
		return syncAppInstallStatus(&install, true)
	case constant.Upgrade:
		upgradeReq := request.AppInstallUpgrade{
			FeishuTransition: req.FeishuTransition,
			InstallID:        install.ID,
			DetailID:         req.DetailId,
			Backup:           req.Backup,
			PullImage:        req.PullImage,
			DeleteImage:      req.DeleteImage,
			DockerCompose:    req.DockerCompose,
			TaskID:           req.TaskID,
		}
		return upgradeInstall(upgradeReq)
	case constant.Reload:
		return opNginx(install.ContainerName, constant.NginxReload)
	case constant.Favorite:
		install.Favorite = req.Favorite
		var maxSort int
		global.DB.Model(&model.AppInstall{}).Where("favorite = ?", req.Favorite).Select("COALESCE(MAX(sort_order),0)").Scan(&maxSort)
		install.SortOrder = maxSort + 1
		return appInstallRepo.Save(context.Background(), &install)
	default:
		return errors.New("operate not support")
	}
}

func applyAppLifecycle(install model.AppInstall, operation constant.AppOperate) error {
	composePath := install.GetComposePath()
	var output string
	var err error
	switch operation {
	case constant.Start:
		output, err = compose.Up(composePath)
	case constant.Stop:
		output, err = compose.Stop(composePath)
	case constant.Restart:
		output, err = compose.Restart(composePath)
	default:
		return buserr.New("ErrInvalidParams")
	}
	if err != nil {
		return handleErr(install, err, output)
	}
	return syncAppInstallStatus(&install, false)
}

func operateTrackedClusterLifecycle(install model.AppInstall, req request.AppInstalledOperate, unlock func()) error {
	id, err := uuid.Parse(req.TaskID)
	if err != nil || id == uuid.Nil || id.String() != req.TaskID {
		return buserr.New("ErrInvalidParams")
	}
	var operation string
	switch req.Operate {
	case constant.Rebuild:
		return rebuildApp(install, req.TaskID, nil, unlock)
	case constant.Start:
		operation = "Run"
		install.Status = constant.StatusStarting
	case constant.Stop:
		operation = "Stop"
	case constant.Restart:
		operation = task.TaskRestart
		install.Status = constant.StatusRestarting
	default:
		return buserr.New("ErrInvalidParams")
	}
	operationTask, err := newAppInstanceTask(install, operation, req.TaskID)
	if err != nil {
		return err
	}
	operationTask.AddSubTaskWithOps(operationTask.Name, func(t *task.Task) error {
		t.Log(operationTask.Name)
		redact := clusterInstallDiagnosticRedactor(install.Env, nil)
		if req.Operate == constant.Stop {
			if err := compose.LifecycleWithTask(install.GetComposePath(), "stop", t, redact); err != nil {
				return err
			}
			return syncAppInstallStatus(&install, true)
		}
		install.Message = ""
		if err := appInstallRepo.UpdateStatus(&install, false); err != nil {
			return err
		}
		command := "up"
		if req.Operate == constant.Restart {
			command = "restart"
		}
		if err := compose.LifecycleWithTask(install.GetComposePath(), command, t, redact); err != nil {
			return err
		}
		return completeTrackedClusterStartup(t, &install)
	}, nil, 0, 0)
	return operationTask.ExecuteAsync(func(err error) {
		defer unlock()
		if err != nil {
			persistTrackedClusterFailure(&install, req.TaskID, err)
		}
	})
}

func persistTrackedClusterFailure(install *model.AppInstall, taskID string, err error) {
	install.Status = constant.StatusUpErr
	install.Message = clusterInstallDiagnosticRedactor(install.Env, nil)(err.Error())
	if err := appInstallRepo.UpdateStatus(install, false); err != nil {
		global.LOG.Warnf("save failed cluster member operation %s: %v", taskID, err)
	}
}

func completeTrackedClusterStartup(t *task.Task, install *model.AppInstall) error {
	t.Log(i18n.GetMsgByKey("UpgradeWaitReady"))
	if err := waitClusterInstallReady(t, *install); err != nil {
		return err
	}
	install.Status = constant.StatusRunning
	install.Message = ""
	return appInstallRepo.UpdateStatus(install, false)
}

func operateAppTask(install model.AppInstall, req request.AppInstalledOperate, onFailure func(error)) error {
	var taskType string
	switch req.Operate {
	case constant.Start:
		taskType = "Run"
		install.Status = constant.StatusStarting
	case constant.Restart:
		taskType = task.TaskRestart
		install.Status = constant.StatusRestarting
	case constant.Stop:
		taskType = "Stop"
		install.Status = constant.StatusWaiting
	default:
		return errors.New("lifecycle script operation not supported")
	}
	install.Message = ""
	if err := appInstallRepo.Save(context.Background(), &install); err != nil {
		return err
	}

	operationTask, err := task.NewTaskWithOps(install.Name, taskType, task.TaskScopeApp, req.TaskID, install.ID)
	if err != nil {
		install.Status = constant.StatusUpErr
		install.Message = err.Error()
		if saveErr := appInstallRepo.Save(context.Background(), &install); saveErr != nil {
			return fmt.Errorf("%w; save failed operation status: %v", err, saveErr)
		}
		return err
	}
	operation := string(req.Operate)
	operationTask.AddSubTaskWithOps(
		task.GetTaskName(install.Name, taskType, task.TaskScopeApp),
		func(t *task.Task) error {
			if req.Operate == constant.Start || req.Operate == constant.Restart {
				if err := resetLocalModelAccountVerification(install); err != nil {
					return err
				}
			}
			if req.UseLifecycleScripts || (install.App.Key == vllmAppKeyForUpgrade && vllm.IsGB10Version(install.Version)) {
				if err := runScript(t, &install, operation); err != nil {
					return err
				}
			} else {
				var out string
				var err error
				switch req.Operate {
				case constant.Start:
					out, err = compose.Up(install.GetComposePath())
				case constant.Stop:
					out, err = compose.Stop(install.GetComposePath())
				case constant.Restart:
					out, err = compose.Restart(install.GetComposePath())
				}
				if strings.TrimSpace(out) != "" {
					t.Log(out)
				}
				if err != nil {
					return err
				}
			}
			if req.Operate == constant.Stop {
				install.Status = constant.StatusStopped
				install.Message = ""
				return appInstallRepo.Save(context.Background(), &install)
			}
			containerNames, err := getContainerNames(install)
			if err != nil {
				return err
			}
			if len(containerNames) == 0 {
				return buserr.WithName("ErrContainerNotFound", install.Name)
			}
			install.ContainerName = strings.Join(containerNames, ",")
			install.Status = constant.StatusRunning
			install.Message = ""
			return appInstallRepo.Save(context.Background(), &install)
		},
		nil,
		0,
		0,
	)
	go func() {
		taskErr := operationTask.Execute()
		if taskErr == nil {
			return
		}
		if onFailure != nil {
			onFailure(taskErr)
			return
		}
		install.Status = constant.StatusUpErr
		install.Message = taskErr.Error()
		_ = appInstallRepo.Save(context.Background(), &install)
	}()
	return nil
}

func (a *AppInstallService) UpdateAppConfig(req request.AppConfigUpdate) error {
	return appInstallRepo.UpdateWebUI(req.InstallID, req.WebUI)
}

func (a *AppInstallService) UpdateSort(req request.AppInstallSort) error {
	for _, item := range req.Items {
		if err := appInstallRepo.BatchUpdateBy(map[string]interface{}{"sort_order": item.SortOrder}, repo.WithByID(item.InstallID)); err != nil {
			return err
		}
	}
	return nil
}

func (a *AppInstallService) Update(req request.AppInstalledUpdate) error {
	return a.UpdateWithBeforeRestart(req, nil)
}

func (a *AppInstallService) UpdateWithBeforeRestart(req request.AppInstalledUpdate, beforeRestart func(*model.AppInstall) error) error {
	installed, err := appInstallRepo.GetFirst(repo.WithByID(req.InstallId))
	if err != nil {
		return err
	}
	if constant.IsClusterApp(installed.App.Key) {
		unlock, err := LockAppOperation(installed.ID)
		if err != nil {
			return err
		}
		defer unlock()
		installed, err = appInstallRepo.GetFirst(repo.WithByID(req.InstallId))
		if err != nil {
			return err
		}
		if err := GuardClusterRestore(installed); err != nil {
			return err
		}
		if err := guardClusterStart(installed); err != nil {
			return err
		}
	}
	if installed.App.Key == "ollama" || installed.App.Key == "vllm" {
		if _, loaded := appUpgradeLocks.LoadOrStore(installed.ID, struct{}{}); loaded {
			return buserr.New("TaskIsExecuting")
		}
		defer appUpgradeLocks.Delete(installed.ID)
		operationTask, err := taskRepo.GetExecutingTask(task.TaskScopeApp, installed.ID)
		if err != nil {
			return err
		}
		if operationTask.ID != "" {
			return buserr.New("TaskIsExecuting")
		}
	}
	oldInstalled := installed
	port, ok := req.Params["PANEL_APP_PORT_HTTP"]
	if ok {
		portN := int(math.Ceil(port.(float64)))
		if portN != installed.HttpPort {
			httpPort, err := checkPort("PANEL_APP_PORT_HTTP", req.Params, false)
			if err != nil {
				return err
			}
			installed.HttpPort = httpPort
		}
	}
	ports, ok := req.Params["PANEL_APP_PORT_HTTPS"]
	if ok {
		portN := int(math.Ceil(ports.(float64)))
		if portN != installed.HttpsPort {
			httpsPort, err := checkPort("PANEL_APP_PORT_HTTPS", req.Params, false)
			if err != nil {
				return err
			}
			installed.HttpsPort = httpsPort
		}
	}

	modelAccountBaseURL := ""
	if installed.App.Key == "ollama" {
		if req.SyncModelAccount != nil {
			installed.SyncModelAccount = *req.SyncModelAccount
		}
		if req.ModelAccountBaseURLType != "" {
			installed.ModelAccountBaseURLType = req.ModelAccountBaseURLType
			installed.ModelAccountBaseURL = req.ModelAccountBaseURL
		} else if installed.SyncModelAccount {
			installed.ModelAccountBaseURLType, installed.ModelAccountBaseURL, err = loadOllamaModelAccountAddress(oldInstalled)
			if err != nil {
				return err
			}
		}
		if installed.SyncModelAccount {
			containerName := installed.ContainerName
			if req.Advanced && req.ContainerName != "" {
				containerName = req.ContainerName
			}
			modelAccountBaseURL, err = ResolveLocalModelAccountBaseURL(installed.ModelAccountBaseURLType, installed.ModelAccountBaseURL, containerName, "11434", installed.HttpPort)
			if err != nil {
				return err
			}
		}
	}

	envPath := path.Join(installed.GetPath(), ".env")
	oldEnvMaps, err := godotenv.Read(envPath)
	if err != nil {
		return err
	}
	prepareAppWeightUpdate(&req, oldEnvMaps)
	backupDockerCompose := installed.DockerCompose
	if req.Advanced && req.EditCompose {
		installed.DockerCompose = req.DockerCompose
	}
	if err := repairLegacyComposePrimary(&installed); err != nil {
		return err
	}
	updateGPU := installed.App.Key == "ollama" && req.GPU != nil
	if req.Advanced || updateGPU {
		composeMap := make(map[string]interface{})
		if err = yaml.Unmarshal([]byte(installed.DockerCompose), &composeMap); err != nil {
			return err
		}
		if req.Advanced && !req.SkipComposeCommonConfig {
			if err = AddDockerComposeCommonParam(composeMap, installed.ServiceName, req.AppContainerConfig, req.Params, installed.App.Key); err != nil {
				return err
			}
		}
		if updateGPU {
			services, _ := composeMap["services"].(map[string]interface{})
			service, ok := services[installed.ServiceName].(map[string]interface{})
			if !ok {
				return buserr.New("ErrFileParse")
			}
			gpuParams := map[string]interface{}{}
			if err := json.Unmarshal([]byte(installed.Env), &gpuParams); err != nil {
				return err
			}
			for key, value := range req.Params {
				gpuParams[key] = value
			}
			if err := ApplyModelGPU(service, req.GPU, gpuParams, "nvidia"); err != nil {
				return err
			}
		}
		composeByte, err := yaml.Marshal(composeMap)
		if err != nil {
			return err
		}
		installed.DockerCompose = string(composeByte)
	}
	if req.Advanced {
		if req.ContainerName == "" {
			req.Params[constant.ContainerName] = installed.ContainerName
		} else {
			req.Params[constant.ContainerName] = req.ContainerName
			if installed.ContainerName != req.ContainerName {
				exist, _ := appInstallRepo.GetFirst(appInstallRepo.WithContainerName(req.ContainerName), appInstallRepo.WithIDNotIs(installed.ID))
				if exist.ID > 0 {
					return buserr.New("ErrContainerName")
				}
				containerExist, err := checkContainerNameIsExist(req.ContainerName, installed.GetPath())
				if err != nil {
					return err
				}
				if containerExist {
					return buserr.New("ErrContainerName")
				}
				installed.ContainerName = req.ContainerName
			}
		}
	}

	backupEnvMaps := maps.Clone(oldEnvMaps)
	mergeAppUpdateEnv(req, oldEnvMaps)
	if oldEnvMaps["PANEL_REDIS_HOST"] != backupEnvMaps["PANEL_REDIS_HOST"] {
		delete(oldEnvMaps, "PANEL_REDIS_HOST_NAME")
	}
	paramByte, err := json.Marshal(oldEnvMaps)
	if err != nil {
		return err
	}
	installed.Env = string(paramByte)
	if err := env.Write(oldEnvMaps, envPath); err != nil {
		return err
	}
	fileOp := files.NewFileOp()
	_ = fileOp.WriteFile(installed.GetComposePath(), strings.NewReader(installed.DockerCompose), constant.DirPerm)
	restoreConfig := func(operationErr error) {
		_ = env.Write(backupEnvMaps, envPath)
		_ = fileOp.WriteFile(installed.GetComposePath(), strings.NewReader(backupDockerCompose), constant.DirPerm)
		failed := oldInstalled
		failed.Status = constant.StatusUpErr
		failed.Message = operationErr.Error()
		_ = appInstallRepo.Save(context.Background(), &failed)
	}
	if installed.App.Key == "ollama" && installed.SyncModelAccount {
		if err := syncOllamaModelAccount(installed, modelAccountBaseURL, true, true); err != nil {
			restoreConfig(err)
			return err
		}
	}
	if beforeRestart != nil {
		if err := beforeRestart(&installed); err != nil {
			restoreConfig(err)
			return err
		}
	}
	if req.UseLifecycleScripts {
		err = operateAppTask(installed, request.AppInstalledOperate{
			InstallId:           installed.ID,
			Operate:             constant.Restart,
			TaskID:              req.TaskID,
			UseLifecycleScripts: true,
		}, restoreConfig)
	} else {
		err = rebuildApp(installed, req.TaskID, restoreConfig, nil)
	}
	if err != nil {
		restoreConfig(err)
		return err
	}

	proxyChanged := hasAppInstallProxyPassChanged(&oldInstalled, &installed)
	currentProxy, currentProxyErr := getAppInstallProxyPass(&installed)
	website, _ := websiteRepo.GetFirst(websiteRepo.WithAppInstallId(installed.ID))
	if proxyChanged && website.ID != 0 && currentProxyErr == nil {
		website.Proxy = currentProxy
		if err := websiteRepo.SaveWithoutCtx(&website); err != nil {
			global.LOG.Error(buserr.WithErr("ErrUpdateBuWebsite", err).Error())
		}
	}
	if proxyChanged && website.ID != 0 && website.Status == constant.StatusRunning && currentProxyErr == nil {
		go func(website model.Website, proxy string) {
			nginxInstall, err := getNginxFull(&website)
			if err != nil {
				global.LOG.Error(buserr.WithErr("ErrUpdateBuWebsite", err).Error())
				return
			}
			config := nginxInstall.SiteConfig.Config
			servers := config.FindServers()
			if len(servers) == 0 {
				global.LOG.Error(buserr.WithErr("ErrUpdateBuWebsite", errors.New("nginx config is not valid")).Error())
				return
			}
			server := servers[0]
			server.UpdateRootProxy([]string{proxy})

			if err := nginx.WriteConfig(config, nginx.IndentedStyle); err != nil {
				global.LOG.Error(buserr.WithErr("ErrUpdateBuWebsite", err).Error())
				return
			}
			if err := nginxCheckAndReload(nginxInstall.SiteConfig.OldContent, config.FilePath, nginxInstall.Install.ContainerName); err != nil {
				global.LOG.Error(buserr.WithErr("ErrUpdateBuWebsite", err).Error())
				return
			}
		}(website, currentProxy)
	}
	if proxyChanged && website.ID != 0 && currentProxyErr != nil {
		global.LOG.Error(buserr.WithErr("ErrUpdateBuWebsite", currentProxyErr).Error())
	}
	return nil
}

func (a *AppInstallService) SyncAll(systemInit bool) error {
	if err := repo.RegisterPgvectorDatabases(global.DB); err != nil {
		return err
	}
	allList, err := appInstallRepo.ListBy(context.Background())
	if err != nil {
		return err
	}
	for _, i := range allList {
		if appInstallOperationInterruptedOnRestart(i.Status) {
			if systemInit {
				i.Status = appInstallOperationFailureStatus(i.Status)
				i.Message = constant.InterruptedMsg
				if err := appInstallRepo.Save(context.Background(), &i); err != nil {
					return err
				}
			} else if err := syncAppInstallStatus(&i, false); err != nil {
				global.LOG.Errorf("sync install app[%s] error,mgs: %s", i.Name, err.Error())
			}
			continue
		}
		if i.Status == constant.StatusWaitingRestart {
			if i.RestorePending {
				i.Status = constant.StatusInstallErr
				i.Message = buserr.New("ErrClusterRestoreIncomplete").Error()
				if err := appInstallRepo.UpdateStatus(&i, true); err != nil {
					return err
				}
				continue
			}
			dockerComposePath := i.GetComposePath()
			_, _ = compose.Up(dockerComposePath)
			i.Status = constant.StatusRunning
			_ = appInstallRepo.Save(context.Background(), &i)
			continue
		}
		if !systemInit {
			if err = syncAppInstallStatus(&i, false); err != nil {
				global.LOG.Errorf("sync install app[%s] error,mgs: %s", i.Name, err.Error())
			}
		}
	}
	return nil
}

func (a *AppInstallService) GetServices(key string) ([]response.AppService, error) {
	var res []response.AppService
	if DatabaseKeys[key] > 0 {
		types := []string{key}
		if key == constant.AppPostgres {
			key = constant.AppPostgresql
		}
		switch key {
		case constant.AppMysql:
			types = []string{constant.AppMysql, constant.AppMysqlCluster}
		case constant.AppPostgresql:
			types = []string{constant.AppPostgresql, constant.AppPgvector, constant.AppPostgresqlCluster}
		case constant.AppRedis:
			types = []string{constant.AppRedis, constant.AppRedisCluster}
		}

		dbs, err := databaseRepo.GetList(repo.WithTypes(types))
		if err != nil {
			return nil, err
		}
		if len(dbs) == 0 {
			return res, nil
		}
		for _, db := range dbs {
			service := response.AppService{
				Label: db.Name,
				Value: db.Name,
			}
			if db.AppInstallID > 0 {
				install, err := appInstallRepo.GetFirst(repo.WithByID(db.AppInstallID))
				if err != nil {
					return nil, err
				}
				paramMap := make(map[string]string)
				if install.Param != "" {
					_ = json.Unmarshal([]byte(install.Param), &paramMap)
				}
				service.Config = paramMap
				service.From = constant.AppResourceLocal
				service.Status = install.Status
			} else {
				service.From = constant.AppResourceRemote
				service.Status = constant.StatusRunning
				if db.Type == constant.AppRedis || db.Type == constant.AppRedisCluster {
					service.Config = map[string]string{"PANEL_REDIS_ROOT_PASSWORD": db.Password}
				} else {
					service.Config = map[string]string{"PANEL_DB_ROOT_PASSWORD": db.Password, "PANEL_DB_ROOT_USER": db.Username}
				}
			}
			res = append(res, service)
		}
	} else {
		app, err := appRepo.GetFirst(appRepo.WithKey(key))
		if err != nil {
			return nil, err
		}
		installs, err := appInstallRepo.ListBy(context.Background(), appInstallRepo.WithAppId(app.ID), appInstallRepo.WithStatus(constant.StatusRunning))
		if err != nil {
			return nil, err
		}
		for _, install := range installs {
			paramMap := make(map[string]string)
			if install.Param != "" {
				_ = json.Unmarshal([]byte(install.Param), &paramMap)
			}
			res = append(res, response.AppService{
				Label:  install.Name,
				Value:  install.ServiceName,
				Config: paramMap,
				Status: install.Status,
			})
		}
	}
	return res, nil
}

func (a *AppInstallService) GetUpdateVersions(req request.AppUpdateVersion) ([]dto.AppVersion, error) {
	install, err := appInstallRepo.GetFirst(repo.WithByID(req.AppInstallID))
	if err != nil {
		return nil, err
	}
	app, err := appRepo.GetFirst(repo.WithByID(install.AppId))
	if err != nil {
		return nil, err
	}
	return getAppUpdateVersions(app, install, req)
}

func getAppUpdateVersions(app model.App, install model.AppInstall, req request.AppUpdateVersion) ([]dto.AppVersion, error) {
	var versions []dto.AppVersion
	if constant.IsClusterApp(app.Key) || isPanelMCPApp(app) {
		return []dto.AppVersion{}, nil
	}
	var feishuLegacy, feishuConfigured, feishuChecked bool
	details, err := appDetailRepo.GetBy(appDetailRepo.WithAppId(app.ID), repo.WithAvailableAppStatus())
	if err != nil {
		return versions, err
	}
	for _, detail := range details {
		if !canAccessVllmVersion(app.Key, detail.Version) {
			continue
		}
		if !isAIGatewayUpgradeVersionAllowed(app.Key, install.Version, detail.Version) {
			continue
		}
		ignores, _ := appIgnoreUpgradeRepo.List(runtimeRepo.WithDetailId(detail.ID), appIgnoreUpgradeRepo.WithScope("version"))
		if len(ignores) > 0 {
			continue
		}
		if isCrossAppVersion(app.Key, install.Version, detail.Version) && !app.CrossVersionUpdate {
			continue
		}
		canUpgrade := isNewerAppVersion(app.Key, detail.Version, install.Version)
		if app.Key == vllmAppKeyForUpgrade {
			currentImage := loadVllmImageFromEnv(install.Env)
			canUpgrade = isVllmUpgradeCandidate(install.Version, detail.Version, currentImage)
		}
		if canUpgrade {
			feishuTarget := app.Key == constant.AppOpenclaw && isOpenclawBundledFeishuVersion(detail.Version)
			if feishuTarget && !feishuChecked && (req.LoadCompose == nil || *req.LoadCompose) {
				conf, readErr := readOpenclawConfig(path.Join(install.GetPath(), "data/conf/openclaw.json"))
				if readErr != nil {
					return versions, readErr
				}
				feishuLegacy, feishuConfigured, err = classifyLegacyFeishu(conf, install.GetPath())
				if err != nil {
					return versions, err
				}
				feishuChecked = true
			}
			if app.Key == constant.AppMysql {
				majorVersion := getMajorVersion(install.Version)
				if !strings.HasPrefix(detail.Version, majorVersion) {
					continue
				}
			}
			versions = append(versions, dto.AppVersion{
				FeishuLegacy:     feishuTarget && feishuLegacy,
				FeishuConfigured: feishuTarget && feishuConfigured,
				Version:          detail.Version,
				DetailId:         detail.ID,
			})
		}
	}
	sort.Slice(versions, func(i, j int) bool {
		return appVersionSortBefore(app.Key, versions[i].Version, versions[j].Version)
	})
	if (req.LoadCompose != nil && !*req.LoadCompose) || (len(versions) == 0 && req.UpdateVersion == "") {
		return versions, nil
	}
	target := 0
	if req.UpdateVersion != "" {
		target = -1
		for i := range versions {
			if versions[i].Version == req.UpdateVersion {
				target = i
				break
			}
		}
		if target == -1 {
			return versions, buserr.New("ErrAppVersionUnavailable")
		}
	}
	for _, detail := range details {
		if detail.ID != versions[target].DetailId {
			continue
		}
		if err := ensureAppDetailCompose(app, &detail); err != nil {
			return versions, err
		}
		content, err := getUpgradeCompose(&install, detail)
		if err != nil {
			return versions, err
		}
		versions[target].DockerCompose = content
		break
	}
	return versions, nil
}

func (a *AppInstallService) ChangeAppPort(req request.PortUpdate) error {
	if common.ScanPort(int(req.Port)) {
		return buserr.WithDetail("ErrPortInUsed", req.Port, nil)
	}

	appInstall, err := appInstallRepo.LoadBaseInfo(req.Key, req.Name)
	if err != nil {
		return nil
	}

	if err := updateInstallInfoInDB(req.Key, req.Name, "port", strconv.FormatInt(req.Port, 10)); err != nil {
		return nil
	}

	appRess, _ := appInstallResourceRepo.GetBy(appInstallResourceRepo.WithLinkId(appInstall.ID))
	for _, appRes := range appRess {
		appInstall, err := appInstallRepo.GetFirst(repo.WithByID(appRes.AppInstallId))
		if err != nil {
			return err
		}
		if _, err := compose.Restart(fmt.Sprintf("%s/%s/%s/docker-compose.yml", global.Dir.AppInstallDir, appInstall.App.Key, appInstall.Name)); err != nil {
			global.LOG.Errorf("docker-compose restart %s[%s] failed, err: %v", appInstall.App.Key, appInstall.Name, err)
		}
	}

	return nil
}

func (a *AppInstallService) DeleteCheck(installID uint) ([]dto.AppResource, error) {
	var res []dto.AppResource
	appInstall, err := appInstallRepo.GetFirst(repo.WithByID(installID))
	if err != nil {
		return nil, err
	}
	websites, _ := websiteRepo.GetBy(websiteRepo.WithAppInstallId(appInstall.ID))
	for _, website := range websites {
		res = append(res, dto.AppResource{
			Type: "website",
			Name: website.PrimaryDomain,
		})
	}
	resources, _ := appInstallResourceRepo.GetBy(appInstallResourceRepo.WithLinkId(appInstall.ID), repo.WithByFrom(constant.AppResourceLocal))
	for _, resource := range resources {
		linkInstall, _ := appInstallRepo.GetFirst(repo.WithByID(resource.AppInstallId))
		if linkInstall.ID > 0 {
			res = append(res, dto.AppResource{
				Type: "app",
				Name: linkInstall.Name,
			})
		} else {
			_ = appInstallResourceRepo.DeleteBy(context.Background(), appInstallResourceRepo.WithAppInstallId(resource.AppInstallId))
		}
	}
	return res, nil
}

func (a *AppInstallService) GetDefaultConfigByKey(key, name string) (string, error) {
	baseInfo, err := appInstallRepo.LoadBaseInfo(key, name)
	if err != nil {
		return "", err
	}

	fileOp := files.NewFileOp()
	filePath := path.Join(global.Dir.AppResourceDir, "remote", baseInfo.Key, baseInfo.Version, "conf")
	if !fileOp.Stat(filePath) {
		filePath = path.Join(global.Dir.AppResourceDir, baseInfo.Key, "versions", baseInfo.Version, "conf")
	}
	if !fileOp.Stat(filePath) {
		return "", buserr.New("ErrPathNotFound")
	}

	if key == constant.AppMysql || key == constant.AppMariaDB || key == constant.AppMysqlCluster {
		filePath = path.Join(filePath, "my.cnf")
	}
	if key == constant.AppRedis || key == constant.AppRedisCluster {
		filePath = path.Join(filePath, "redis.conf")
	}
	if key == constant.AppOpenresty {
		filePath = path.Join(filePath, "nginx.conf")
	}
	contentByte, err := os.ReadFile(filePath)
	if err != nil {
		return "", err
	}
	return string(contentByte), nil
}

func (a *AppInstallService) GetParams(id uint) (*response.AppConfig, error) {
	return a.getParams(id, false)
}

func (a *AppInstallService) GetUpgradePreview(id uint) (*response.AppConfig, error) {
	return a.getParams(id, true)
}

func (a *AppInstallService) getParams(id uint, upgradePreview bool) (*response.AppConfig, error) {
	var (
		params  []response.AppParam
		appForm dto.AppForm
		res     response.AppConfig
	)
	install, err := appInstallRepo.GetFirst(repo.WithByID(id))
	if err != nil {
		return nil, err
	}
	if install.App.Key == "" {
		return nil, buserr.New("ErrRecordNotFound")
	}
	res.AppKey = install.App.Key
	detail, err := appDetailRepo.GetFirst(repo.WithByID(install.AppDetailId))
	if err != nil {
		return nil, err
	}
	if detail.ID == 0 {
		if !upgradePreview {
			return nil, buserr.WithName("ErrInstalledVersionDetailMissing", install.Version)
		}
	} else if err = json.Unmarshal([]byte(detail.Params), &appForm); err != nil {
		return nil, buserr.WithNameAndErr("ErrFileParseApp", "app_details.params", err)
	}
	envs, err := parseAppInstallEnv(install.Env)
	if err != nil {
		return nil, err
	}
	if upgradePreview {
		if err := validateAppDetailCompose([]byte(install.DockerCompose)); err != nil {
			return nil, err
		}
		res.DockerCompose = install.DockerCompose
		return currentAppComposeConfig(install, detail, &res, true)
	}
	for _, form := range appForm.FormFields {
		if v, ok := envs[form.EnvKey]; ok {
			appParam := response.AppParam{
				Edit:     false,
				Key:      form.EnvKey,
				Rule:     form.Rule,
				Type:     form.Type,
				Multiple: form.Multiple,
				Required: form.Required,
			}
			if form.Edit {
				appParam.Edit = true
			}
			appParam.LabelZh = form.LabelZh
			appParam.LabelEn = form.LabelEn
			appParam.Label = form.Label
			appParam.Value = v
			if name, _ := envs["PANEL_REDIS_HOST_NAME"].(string); form.Type == "service" && form.EnvKey == "PANEL_REDIS_HOST" && name != "" {
				appParam.ShowValue = name
			} else if form.Type == "service" {
				appInstall, _ := appInstallRepo.GetFirst(appInstallRepo.WithServiceName(v.(string)))
				appParam.ShowValue = appInstall.Name
			} else if form.Type == "select" {
				if form.Multiple {
					if v == "" {
						appParam.Value = []string{}
					} else {
						if str, ok := v.(string); ok {
							appParam.Value = strings.Split(str, ",")
						}
					}
				} else {
					for _, fv := range form.Values {
						if fv.Value == v {
							appParam.ShowValue = fv.Label
							break
						}
					}
				}
				appParam.Values = form.Values
			} else if form.Type == "apps" {
				if m, ok := form.Child.(map[string]interface{}); ok {
					result := make(map[string]string)
					for key, value := range m {
						if strVal, ok := value.(string); ok {
							result[key] = strVal
						}
					}
					if envKey, ok := result["envKey"]; ok {
						serviceName := envs[envKey]
						if serviceName != nil {
							appInstall, _ := appInstallRepo.GetFirst(appInstallRepo.WithServiceName(serviceName.(string)))
							appParam.ShowValue = appInstall.Name
						}
					}
				}
			}

			params = append(params, appParam)
		} else {
			params = append(params, response.AppParam{
				Edit:     form.Edit,
				Key:      form.EnvKey,
				Rule:     form.Rule,
				Type:     form.Type,
				LabelZh:  form.LabelZh,
				LabelEn:  form.LabelEn,
				Value:    form.Default,
				Values:   form.Values,
				Multiple: form.Multiple,
				Required: form.Required,
				Label:    form.Label,
			})
		}
	}

	config := getAppCommonConfig(envs)
	config.DockerCompose = install.DockerCompose
	res.Params = params
	res.Name = install.Name
	res.HttpPort = install.HttpPort
	res.SyncModelAccount = install.SyncModelAccount
	res.ModelAccountBaseURLType = install.ModelAccountBaseURLType
	res.ModelAccountBaseURL = install.ModelAccountBaseURL
	if install.App.Key == "ollama" {
		var project map[string]interface{}
		if err := yaml.Unmarshal([]byte(install.DockerCompose), &project); err != nil {
			return nil, err
		}
		services, _ := project["services"].(map[string]interface{})
		service, ok := services[install.ServiceName].(map[string]interface{})
		if !ok {
			return nil, buserr.New("ErrFileParse")
		}
		res.GPU = ReadModelGPU(service, envs, "nvidia")
		res.ModelAccountBaseURLType, res.ModelAccountBaseURL, err = loadOllamaModelAccountAddress(install)
		if err != nil {
			return nil, err
		}
	}
	if config.ContainerName == "" {
		config.ContainerName = install.ContainerName
	}
	res.AppContainerConfig = config
	res.HostMode = isHostModel(install.DockerCompose)
	res.RestartPolicy = getRestartPolicy(install.DockerCompose, install.ServiceName, install.App.Key)
	res.WebUI = install.WebUI
	res.Type = install.App.Type
	return currentAppComposeConfig(install, detail, &res, false)
}

func currentAppComposeConfig(install model.AppInstall, detail model.AppDetail, res *response.AppConfig, upgradePreview bool) (*response.AppConfig, error) {
	res.RawCompose = install.DockerCompose
	if install.App.Key == vllmAppKeyForUpgrade {
		if !upgradePreview {
			if _, err := composeEqualExceptImage(res.RawCompose, install.DockerCompose); err != nil {
				return nil, err
			}
		}
		return res, nil
	}
	if detail.ID != 0 {
		err := ensureAppDetailCompose(install.App, &detail)
		if err == nil {
			res.RawCompose, err = getUpgradeCompose(&install, detail)
			if err != nil {
				return nil, err
			}
			equal, err := composeEqualExceptImage(res.RawCompose, install.DockerCompose)
			if err != nil {
				return nil, err
			}
			res.IsEdit = !equal
			return res, nil
		}
		var businessErr buserr.BusinessError
		if !errors.As(err, &businessErr) {
			return nil, err
		}
		localTemplateRemoved := upgradePreview && detail.Status == constant.AppTakeDown &&
			(install.App.IsLocalApp() || install.App.IsCustomApp()) && errors.Is(businessErr.Err, os.ErrNotExist)
		if businessErr.Msg != "ErrAppVersionUnavailable" && !localTemplateRemoved {
			return nil, err
		}
	}
	// A removed template cannot prove the instance is unmodified.
	if !upgradePreview {
		if err := validateAppDetailCompose([]byte(install.DockerCompose)); err != nil {
			return nil, err
		}
	}
	res.IsEdit = true
	res.CurrentTemplateUnavailable = upgradePreview
	return res, nil
}

func syncAppInstallStatus(appInstall *model.AppInstall, force bool) error {
	if appInstall.App.Key == "ollama" || appInstall.App.Key == "vllm" {
		operationTask, err := taskRepo.GetExecutingTask(task.TaskScopeApp, appInstall.ID)
		if err != nil {
			return err
		}
		appInstall.TaskID = operationTask.ID
		if operationTask.ID != "" {
			appInstall.Status = localEngineTaskStatus(operationTask.Operate, appInstall.Status)
			return nil
		}
		force = true
	} else {
		operation := ""
		switch appInstall.Status {
		case constant.StatusInstalling:
			operation = task.TaskInstall
		case constant.StatusUpgrading:
			operation = task.TaskUpgrade
		case constant.StatusRebuilding:
			operation = task.TaskBuild
		case constant.StatusUninstalling:
			operation = task.TaskUninstall
		case constant.StatusStarting:
			operation = "Run"
		case constant.StatusWaiting:
			operation = "Stop"
		case constant.StatusRestarting:
			operation = task.TaskRestart
		}
		if operation != "" {
			if err := reconcileAppInstallTaskFailure(appInstall, operation, global.DB, global.TaskDB); err != nil {
				return err
			}
		}
		switch appInstall.Status {
		case constant.StatusInstalling, constant.StatusRebuilding, constant.StatusUpgrading, constant.StatusUninstalling,
			constant.StatusStarting, constant.StatusWaiting:
			return nil
		case constant.StatusRestarting:
			count, err := taskRepo.CountExecutingTask(repo.WithByType(task.TaskScopeApp), taskRepo.WithResourceID(appInstall.ID), taskRepo.WithOperate(task.TaskRestart))
			if err != nil {
				return err
			}
			if count > 0 {
				return nil
			}
		case constant.StatusInstallErr, constant.StatusUpgradeErr, constant.StatusUpErr:
			if !force {
				return nil
			}
		}
	}
	cli, err := docker.NewClient()
	if err != nil {
		return err
	}
	defer cli.Close()

	var (
		containers     []container.Summary
		containersMap  map[string]container.Summary
		containerNames = strings.Split(appInstall.ContainerName, ",")
	)
	if appInstall.App.Key == "vllm" {
		containers, err = cli.ListAllContainers()
	} else {
		containers, err = cli.ListContainersByName(containerNames)
	}
	if err != nil {
		return err
	}
	containersMap = make(map[string]container.Summary)
	for _, con := range containers {
		containersMap[con.Names[0]] = con
	}
	synAppInstall(containersMap, appInstall, force)
	return nil
}

func SyncAppInstallStatus(appInstall *model.AppInstall, force bool) error {
	return syncAppInstallStatus(appInstall, force)
}

func updateInstallInfoInDB(appKey, appName, param string, value interface{}) error {
	if param != "password" && param != "port" && param != "user-password" {
		return nil
	}
	appInstall, err := appInstallRepo.LoadBaseInfo(appKey, appName)
	if err != nil {
		return nil
	}
	envPath := fmt.Sprintf("%s/%s/.env", appInstall.AppPath, appInstall.Name)
	lineBytes, err := os.ReadFile(envPath)
	if err != nil {
		return err
	}

	envKey := ""
	switch param {
	case "password":
		if appKey == "mysql" || appKey == "mariadb" || appKey == "postgresql" || appKey == constant.AppPgvector || appKey == "mongodb" {
			envKey = "PANEL_DB_ROOT_PASSWORD="
		} else {
			envKey = "PANEL_REDIS_ROOT_PASSWORD="
		}
	case "port":
		envKey = "PANEL_APP_PORT_HTTP="
	default:
		envKey = "PANEL_DB_USER_PASSWORD="
	}
	files := strings.Split(string(lineBytes), "\n")
	var newFiles []string
	for _, line := range files {
		if strings.HasPrefix(line, envKey) {
			newFiles = append(newFiles, fmt.Sprintf("%s%v", envKey, value))
		} else {
			newFiles = append(newFiles, line)
		}
	}
	file, err := os.OpenFile(envPath, os.O_WRONLY|os.O_TRUNC, constant.FilePerm)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.WriteString(strings.Join(newFiles, "\n"))
	if err != nil {
		return err
	}

	oldVal, newVal := "", ""
	if param == "password" {
		oldVal = fmt.Sprintf("\"PANEL_DB_ROOT_PASSWORD\":\"%v\"", appInstall.Password)
		newVal = fmt.Sprintf("\"PANEL_DB_ROOT_PASSWORD\":\"%v\"", value)
		if appKey == "redis" {
			oldVal = fmt.Sprintf("\"PANEL_REDIS_ROOT_PASSWORD\":\"%v\"", appInstall.Password)
			newVal = fmt.Sprintf("\"PANEL_REDIS_ROOT_PASSWORD\":\"%v\"", value)
		}
		_ = appInstallRepo.BatchUpdateBy(map[string]interface{}{
			"param": strings.ReplaceAll(appInstall.Param, oldVal, newVal),
			"env":   strings.ReplaceAll(appInstall.Env, oldVal, newVal),
		}, repo.WithByID(appInstall.ID))
		if appKey == "mysql" || appKey == "postgresql" || appKey == constant.AppPgvector || appKey == "mongodb" {
			return nil
		}
	}
	if param == "user-password" {
		oldVal = fmt.Sprintf("\"PANEL_DB_USER_PASSWORD\":\"%v\"", appInstall.UserPassword)
		newVal = fmt.Sprintf("\"PANEL_DB_USER_PASSWORD\":\"%v\"", value)
		_ = appInstallRepo.BatchUpdateBy(map[string]interface{}{
			"param": strings.ReplaceAll(appInstall.Param, oldVal, newVal),
			"env":   strings.ReplaceAll(appInstall.Env, oldVal, newVal),
		}, repo.WithByID(appInstall.ID))
	}
	if param == "port" {
		oldVal = fmt.Sprintf("\"PANEL_APP_PORT_HTTP\":%v", appInstall.Port)
		newVal = fmt.Sprintf("\"PANEL_APP_PORT_HTTP\":%v", value)
		_ = appInstallRepo.BatchUpdateBy(map[string]interface{}{
			"param":     strings.ReplaceAll(appInstall.Param, oldVal, newVal),
			"env":       strings.ReplaceAll(appInstall.Env, oldVal, newVal),
			"http_port": value,
		}, repo.WithByID(appInstall.ID))
	}

	ComposeFile := fmt.Sprintf("%s/%s/%s/docker-compose.yml", global.Dir.AppInstallDir, appKey, appInstall.Name)
	stdout, err := compose.Down(ComposeFile)
	if err != nil {
		return errors.New(stdout)
	}
	stdout, err = compose.Up(ComposeFile)
	if err != nil {
		return errors.New(stdout)
	}
	return nil
}

func (a *AppInstallService) GetAppInstallInfo(installID uint) (*response.AppInstallInfo, error) {
	appInstall, err := appInstallRepo.GetFirst(repo.WithByID(installID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &response.AppInstallInfo{Status: constant.StatusDeleted}, nil
	}
	if err != nil {
		return nil, err
	}
	_ = syncAppInstallStatus(&appInstall, false)
	appInstall, err = appInstallRepo.GetFirst(repo.WithByID(installID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &response.AppInstallInfo{Status: constant.StatusDeleted}, nil
	}
	if err != nil {
		return nil, err
	}
	var envMap map[string]interface{}
	err = json.Unmarshal([]byte(appInstall.Env), &envMap)
	if err != nil {
		return nil, err
	}
	res := &response.AppInstallInfo{
		ID:          appInstall.ID,
		Name:        appInstall.Name,
		Version:     appInstall.Version,
		Container:   appInstall.ContainerName,
		HttpPort:    appInstall.HttpPort,
		Status:      appInstall.Status,
		Message:     appInstall.Message,
		AppKey:      appInstall.App.Key,
		Env:         envMap,
		ComposePath: appInstall.GetComposePath(),
	}
	if constant.IsClusterApp(appInstall.App.Key) {
		res.RecoveryRequired, res.RecoveryTaskID = ReadClusterUpgradeRecovery(appInstall)
		res.RestorePending = appInstall.RestorePending
	}
	for k, v := range envMap {
		if strings.Contains(strings.ToUpper(k), "PANEL_APP_PORT") {
			var port int
			switch val := v.(type) {
			case int:
				port = val
			case string:
				port, err = strconv.Atoi(val)
				if err != nil {
					continue
				}
			default:
				continue
			}
			res.AppPorts = append(res.AppPorts, port)
		}
	}
	return res, nil
}
