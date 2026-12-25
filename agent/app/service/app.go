package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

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
	"github.com/1Panel-dev/1Panel/agent/utils/appicon"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"github.com/1Panel-dev/1Panel/agent/utils/req_helper"
	"github.com/1Panel-dev/1Panel/agent/utils/xpack"
	"gopkg.in/yaml.v3"
)

var (
	appStoreSyncMu  sync.Mutex
	appStoreSyncing bool
)

type AppService struct {
}

type IAppService interface {
	PageApp(ctx *gin.Context, req request.AppSearch) (*response.AppRes, error)
	GetAppTags(ctx *gin.Context) ([]response.TagDTO, error)
	GetApp(ctx *gin.Context, key string) (*response.AppDTO, error)
	GetAppDetail(appId uint, version, appType string) (response.AppDetailDTO, error)
	Install(req request.AppInstallCreate, executeScript bool) (*model.AppInstall, error)
	SyncAppListFromRemote(taskID string) error
	GetAppUpdate() (*response.AppUpdateRes, error)
	GetAppDetailByID(id uint) (*response.AppDetailDTO, error)
	SyncAppListFromLocal(taskID string)
	GetAppIcon(key string) ([]byte, string, string, error)
	GetAppDetailByKey(appKey, version string) (response.AppDetailSimpleDTO, error)
}

type AppInstallHooks struct {
	RestorePending bool
	AfterCreate    func(appInstall *model.AppInstall) error
	AfterCopyData  func(appInstall *model.AppInstall) error
	BeforeStart    func(*model.AppInstall, *task.Task) error
	AfterStart     func(*model.AppInstall, *task.Task) error
	AfterFinish    func()
	PrepareSiteDir func(model.App, model.AppDetail, request.AppInstallCreate, *task.Task) error
}

func NewIAppService() IAppService {
	return &AppService{}
}

func (a AppService) PageApp(ctx *gin.Context, req request.AppSearch) (*response.AppRes, error) {
	opts := []repo.DBOption{repo.WithAvailableAppStatus(), appRepo.OrderByRecommend(), appRepo.WithKeyNotIn(constant.ClusterAppKeys())}
	if req.Name != "" {
		opts = append(opts, appRepo.WithByLikeName(strings.TrimSpace(req.Name)))
	}
	if req.Type != "" {
		opts = append(opts, appRepo.WithType(req.Type))
	}
	if req.Recommend {
		opts = append(opts, appRepo.GetRecommend())
	}
	if req.Resource != "" && req.Resource != "all" {
		opts = append(opts, appRepo.WithResource(req.Resource))
	}

	if req.ShowCurrentArch {
		info, err := NewIDashboardService().LoadOsInfo()
		if err != nil {
			return nil, err
		}
		kernelArch := info.KernelArch
		if kernelArch == "aarch64" {
			kernelArch = "arm64"
		}
		opts = append(opts, appRepo.WithArch(kernelArch))
	}
	if len(req.Tags) != 0 {
		tags, err := tagRepo.GetByKeys(req.Tags)
		if err != nil {
			return nil, err
		}
		var tagIds []uint
		for _, t := range tags {
			tagIds = append(tagIds, t.ID)
		}
		appTags, err := appTagRepo.GetByTagIds(tagIds)
		if err != nil {
			return nil, err
		}
		var appIds []uint
		for _, t := range appTags {
			appIds = append(appIds, t.AppId)
		}
		opts = append(opts, repo.WithByIDs(appIds))
	}
	res := &response.AppRes{}

	total, apps, err := appRepo.Page(req.Page, req.PageSize, opts...)
	if err != nil {
		return nil, err
	}
	appDTOs := make([]*response.AppItem, 0)
	info := &dto.SettingInfo{}
	if req.Type == "php" {
		info, _ = NewISettingService().GetSettingInfo()
	}
	lang := strings.ToLower(common.GetLang(ctx))
	for _, ap := range apps {
		if req.Type == "php" {
			if !global.CONF.Base.IsOffline && (ap.RequiredPanelVersion == 0 || !common.CompareAppVersion(common.GetSystemVersion(info.SystemVersion), fmt.Sprintf("%f", ap.RequiredPanelVersion))) {
				continue
			}
		}
		appDTO := &response.AppItem{
			ID:                  ap.ID,
			Name:                ap.Name,
			Key:                 ap.Key,
			Icon:                appicon.RemoteURL(ap.Icon),
			Limit:               ap.Limit,
			GpuSupport:          ap.GpuSupport,
			Recommend:           ap.Recommend,
			Description:         ap.GetDescription(ctx),
			Type:                ap.Type,
			BatchInstallSupport: ap.BatchInstallSupport,
		}
		appDTOs = append(appDTOs, appDTO)
		tags, err := getAppTags(ap.ID, lang)
		if err != nil {
			continue
		}
		for _, tag := range tags {
			appDTO.Tags = append(appDTO.Tags, tag.Name)
		}
		if ap.Type == constant.RuntimePHP || ap.Type == constant.RuntimeGo || ap.Type == constant.RuntimeNode || ap.Type == constant.RuntimePython || ap.Type == constant.RuntimeJava || ap.Type == constant.RuntimeDotNet {
			details, _ := appDetailRepo.GetBy(appDetailRepo.WithAppId(ap.ID))
			var ids []uint
			if len(details) == 0 {
				continue
			}
			for _, d := range details {
				ids = append(ids, d.ID)
			}
			runtimes, _ := runtimeRepo.List(runtimeRepo.WithDetailIdsIn(ids))
			appDTO.Installed = len(runtimes) > 0
		} else {
			installs, _ := appInstallRepo.ListBy(context.Background(), appInstallRepo.WithAppId(ap.ID))
			appDTO.Installed = len(installs) > 0
		}
	}
	res.Items = appDTOs
	res.Total = total

	return res, nil
}

func (a AppService) GetAppTags(ctx *gin.Context) ([]response.TagDTO, error) {
	tags, err := tagRepo.All()
	if err != nil {
		return nil, err
	}
	var res []response.TagDTO
	lang := strings.ToLower(common.GetLang(ctx))
	for _, tag := range tags {
		tagDTO := response.TagDTO{
			ID:  tag.ID,
			Key: tag.Key,
		}
		var translations = make(map[string]string)
		_ = json.Unmarshal([]byte(tag.Translations), &translations)
		if name, ok := translations[lang]; ok {
			tagDTO.Name = name
		}
		res = append(res, tagDTO)
	}
	return res, nil
}

func (a AppService) GetApp(ctx *gin.Context, key string) (*response.AppDTO, error) {
	var appDTO response.AppDTO
	if key == "postgres" {
		key = "postgresql"
	}
	app, err := appRepo.GetFirst(appRepo.WithKey(key))
	if err != nil {
		return nil, err
	}
	appDTO.App = app
	appDTO.ClusterOnly = constant.IsClusterApp(app.Key)
	appDTO.App.Description = app.GetDescription(ctx)
	details, err := appDetailRepo.GetBy(appDetailRepo.WithAppId(app.ID), repo.WithAvailableAppStatus())
	if err != nil {
		return nil, err
	}
	appDTO.Versions = getAppVersions(key, details)
	tags, err := getAppTags(app.ID, strings.ToLower(common.GetLang(ctx)))
	if err != nil {
		return nil, err
	}
	appDTO.Tags = tags
	return &appDTO, nil
}

// GetAvailableAppDetail selects a target for a new install or upgrade.
func GetAvailableAppDetail(opts ...repo.DBOption) (model.AppDetail, error) {
	detail, err := appDetailRepo.GetFirst(append(opts, repo.WithAvailableAppStatus())...)
	if err == nil && detail.ID == 0 {
		return detail, buserr.New("ErrAppVersionUnavailable")
	}
	return detail, err
}

func AppVersionUnavailableError(err error) error {
	if errors.Is(err, repo.ErrAppVersionUnavailable) {
		return buserr.New("ErrAppVersionUnavailable")
	}
	return err
}

func (a AppService) GetAppDetailByKey(appKey, version string) (response.AppDetailSimpleDTO, error) {
	var appDetailDTO response.AppDetailSimpleDTO
	app, err := appRepo.GetFirst(appRepo.WithKey(appKey))
	if err != nil {
		return appDetailDTO, err
	}
	if err = checkVllmVersionAccess(app.Key, version); err != nil {
		return appDetailDTO, err
	}
	appDetail, err := GetAvailableAppDetail(appDetailRepo.WithAppId(app.ID), appDetailRepo.WithVersion(version))
	if err != nil {
		return appDetailDTO, err
	}
	appDetailDTO.ID = appDetail.ID
	return appDetailDTO, nil
}

func (a AppService) GetAppDetail(appID uint, version, appType string) (response.AppDetailDTO, error) {
	var (
		appDetailDTO response.AppDetailDTO
		opts         []repo.DBOption
	)
	opts = append(opts, appDetailRepo.WithAppId(appID), appDetailRepo.WithVersion(version))
	detail, err := appDetailRepo.GetFirst(opts...)
	if err != nil {
		return appDetailDTO, err
	}
	app, err := appRepo.GetFirst(repo.WithByID(detail.AppId))
	if err != nil {
		return appDetailDTO, err
	}
	if err = checkVllmVersionAccess(app.Key, detail.Version); err != nil {
		return appDetailDTO, err
	}
	appDetailDTO.AppDetail = detail
	appDetailDTO.Enable = detail.Status != constant.AppTakeDown

	if appType == "runtime" {
		fileOp := files.NewFileOp()

		versionPath := filepath.Join(app.GetAppResourcePath(), detail.Version)
		if err = downloadApp(app, detail, nil, nil); err != nil && !fileOp.Stat(versionPath) {
			return appDetailDTO, err
		}
		packageReady := err == nil
		if packageReady && app.Resource == constant.AppResourceRemote {
			detail.Update = false
			appDetailDTO.Update = false
		}
		if packageReady && strings.TrimSpace(detail.DockerCompose) == "" {
			compose, err := fileOp.GetContent(filepath.Join(versionPath, "docker-compose.yml"))
			if err != nil {
				return appDetailDTO, err
			}
			if err := cacheAppDetailCompose(&detail, compose); err != nil {
				return appDetailDTO, err
			}
		}
		switch app.Type {
		case constant.RuntimePHP:
			paramMap := make(map[string]interface{})
			if app.Resource == constant.AppResourceRemote {
				if err = json.Unmarshal([]byte(detail.Params), &paramMap); err != nil {
					return appDetailDTO, err
				}
				appDetailDTO.Params = paramMap
			} else {
				paramsPath := filepath.Join(versionPath, "data.yml")
				if !fileOp.Stat(paramsPath) {
					return appDetailDTO, buserr.WithDetail("ErrFileNotExist", paramsPath, nil)
				}
				param, err := fileOp.GetContent(paramsPath)
				if err != nil {
					return appDetailDTO, err
				}
				if err = yaml.Unmarshal(param, &paramMap); err != nil {
					return appDetailDTO, err
				}
				appDetailDTO.Params = paramMap["additionalProperties"]
			}
			composePath := filepath.Join(versionPath, "docker-compose.yml")
			if !fileOp.Stat(composePath) {
				return appDetailDTO, buserr.WithDetail("ErrFileNotExist", composePath, nil)
			}
			compose, err := fileOp.GetContent(composePath)
			if err != nil {
				return appDetailDTO, err
			}
			if err := validateAppDetailCompose(compose); err != nil {
				return appDetailDTO, err
			}
			var composeMap struct {
				Services map[string]interface{} `yaml:"services"`
			}
			if err := yaml.Unmarshal(compose, &composeMap); err != nil {
				return appDetailDTO, err
			}
			for k := range composeMap.Services {
				appDetailDTO.Image = k
			}
		}
	} else {
		paramMap := make(map[string]interface{})
		if err := json.Unmarshal([]byte(detail.Params), &paramMap); err != nil {
			return appDetailDTO, err
		}
		appDetailDTO.Params = paramMap
	}

	if err := ensureAppDetailCompose(app, &detail); err != nil {
		return appDetailDTO, err
	}
	appDetailDTO.DockerCompose = detail.DockerCompose

	appDetailDTO.HostMode = isHostModel(appDetailDTO.DockerCompose)

	if err := checkLimit(app); err != nil {
		appDetailDTO.Enable = false
	}
	appDetailDTO.Architectures = app.Architectures
	appDetailDTO.MemoryRequired = app.MemoryRequired
	appDetailDTO.GpuSupport = app.GpuSupport
	return appDetailDTO, nil
}
func (a AppService) GetAppDetailByID(id uint) (*response.AppDetailDTO, error) {
	res := &response.AppDetailDTO{}
	appDetail, err := appDetailRepo.GetFirst(repo.WithByID(id))
	if err != nil {
		return nil, err
	}
	app, err := appRepo.GetFirst(repo.WithByID(appDetail.AppId))
	if err != nil {
		return nil, err
	}
	if err := ensureAppDetailCompose(app, &appDetail); err != nil {
		return nil, err
	}
	res.AppDetail = appDetail
	paramMap := make(map[string]interface{})
	if err := json.Unmarshal([]byte(appDetail.Params), &paramMap); err != nil {
		return nil, err
	}
	res.Params = paramMap
	res.HostMode = isHostModel(appDetail.DockerCompose)
	return res, nil
}

func (a AppService) Install(req request.AppInstallCreate, executeScript bool) (appInstall *model.AppInstall, err error) {
	return a.InstallWithHooks(req, executeScript, nil)
}

func (a AppService) InstallWithHooks(req request.AppInstallCreate, executeScript bool, hooks *AppInstallHooks) (*model.AppInstall, error) {
	return a.installWithHooks(req, executeScript, hooks, false)
}

func (a AppService) InstallCluster(req request.AppInstallCreate, executeScript bool) (*model.AppInstall, error) {
	return a.installWithHooks(req, executeScript, nil, true)
}

func (a AppService) InstallClusterWithHooks(req request.AppInstallCreate, hooks *AppInstallHooks) (*model.AppInstall, error) {
	return a.installWithHooks(req, true, hooks, true)
}

func (a AppService) installWithHooks(req request.AppInstallCreate, executeScript bool, hooks *AppInstallHooks, cluster bool) (appInstall *model.AppInstall, err error) {
	var (
		httpPort  int
		httpsPort int
		appDetail model.AppDetail
		app       model.App
	)
	appDetail, err = GetAvailableAppDetail(repo.WithByID(req.AppDetailId))
	if err != nil {
		return
	}
	app, err = appRepo.GetFirst(repo.WithByID(appDetail.AppId))
	if err != nil {
		return
	}
	if isPanelMCPApp(app) {
		return nil, buserr.New("ErrPanelMCPAppOnly")
	}
	if err = validateClusterAppInstall(app.Key, appDetail.Version, cluster); err != nil {
		return
	}
	if err = docker.CreateDefaultDockerNetwork(); err != nil {
		err = buserr.WithDetail("Err1PanelNetworkFailed", err.Error(), nil)
		return
	}
	if list, _ := appInstallRepo.ListBy(context.Background(), repo.WithByLowerName(req.Name)); len(list) > 0 {
		if cluster {
			return nil, buserr.New("ErrClusterInstallNameInUse")
		}
		return nil, buserr.New("ErrAppNameExist")
	}
	if err = checkVllmVersionAccess(app.Key, appDetail.Version); err != nil {
		return
	}
	if DatabaseKeys[app.Key] > 0 {
		if existDatabases, _ := databaseRepo.GetList(repo.WithByName(req.Name)); len(existDatabases) > 0 {
			if cluster {
				return nil, buserr.New("ErrClusterInstallNameInUse")
			}
			return nil, buserr.New("ErrRemoteExist")
		}
	}
	if hostName, ok := req.Params["PANEL_DB_HOST"]; ok {
		database, _ := databaseRepo.Get(repo.WithByName(hostName.(string)))
		if database.AppInstallID > 0 {
			databaseInstall, _ := appInstallRepo.GetFirst(repo.WithByID(database.AppInstallID))
			if databaseInstall.Status != constant.StatusRunning {
				return nil, buserr.WithName("ErrAppIsDown", databaseInstall.Name)
			}
		}
	}
	if err = resolveRedisParams(req.Params, appDetail.Params, false); err != nil {
		return nil, err
	}
	for key := range req.Params {
		if !strings.Contains(key, "PANEL_APP_PORT") {
			continue
		}
		var port int
		port, err = checkPort(key, req.Params, cluster)
		if err != nil {
			return
		}
		if key == "PANEL_APP_PORT_HTTP" {
			httpPort = port
		}
		if key == "PANEL_APP_PORT_HTTPS" {
			httpsPort = port
		}
	}

	if err = checkRequiredAndLimit(app); err != nil {
		return
	}

	appInstall = &model.AppInstall{
		Name:        req.Name,
		AppId:       appDetail.AppId,
		AppDetailId: appDetail.ID,
		Version:     appDetail.Version,
		Status:      constant.StatusInstalling,
		HttpPort:    httpPort,
		HttpsPort:   httpsPort,
		App:         app,
	}
	composeMap := make(map[string]interface{})
	composeContent := req.DockerCompose
	if !req.EditCompose {
		if err = ensureAppDetailCompose(app, &appDetail); err != nil {
			return
		}
		composeContent = appDetail.DockerCompose
	}
	if err = yaml.Unmarshal([]byte(composeContent), &composeMap); err != nil {
		return
	}
	servicesMap, ok := composeMap["services"].(map[string]interface{})
	if !ok || len(servicesMap) == 0 {
		return nil, buserr.New("ErrFileParse")
	}
	containerName := constant.ContainerPrefix + app.Key + "-" + common.RandStr(4)
	if req.Advanced && req.ContainerName != "" {
		containerName = req.ContainerName
		appInstalls, _ := appInstallRepo.ListBy(context.Background(), appInstallRepo.WithContainerName(containerName))
		if len(appInstalls) > 0 {
			err = buserr.New("ErrContainerName")
			return
		}
		containerExist := false
		containerExist, err = checkContainerNameIsExist(req.ContainerName, appInstall.GetPath())
		if err != nil {
			return
		}
		if containerExist {
			err = buserr.New("ErrContainerName")
			return
		}
	}
	delete(req.Params, constant.AppCPUShares)
	delete(req.Params, constant.AppBlkioWeight)
	req.Params[constant.ContainerName] = containerName
	appInstall.ContainerName = containerName

	modelAccountBaseURL := ""
	if app.Key == "ollama" {
		appInstall.SyncModelAccount = req.SyncModelAccount == nil || *req.SyncModelAccount
		appInstall.ModelAccountBaseURLType = req.ModelAccountBaseURLType
		if appInstall.ModelAccountBaseURLType == "" {
			appInstall.ModelAccountBaseURLType = "container"
		}
		appInstall.ModelAccountBaseURL = req.ModelAccountBaseURL
	}
	if app.Key == "ollama" && appInstall.SyncModelAccount {
		modelAccountBaseURL, err = ResolveLocalModelAccountBaseURL(req.ModelAccountBaseURLType, req.ModelAccountBaseURL, containerName, "11434", httpPort)
		if err != nil {
			return
		}
	}

	serviceName := selectPrimaryComposeService(servicesMap, composeContent, app.Key)
	newServiceName := strings.ToLower(appInstall.Name)
	if app.Limit == 0 && newServiceName != serviceName && len(servicesMap) == 1 && !req.KeepServiceName {
		servicesMap[newServiceName] = servicesMap[serviceName]
		delete(servicesMap, serviceName)
		serviceName = newServiceName
	}
	appInstall.ServiceName = serviceName

	if !req.SkipComposeCommonConfig {
		if err = AddDockerComposeCommonParam(composeMap, appInstall.ServiceName, req.AppContainerConfig, req.Params, app.Key); err != nil {
			return
		}
	}
	var (
		composeByte []byte
		paramByte   []byte
	)
	if (app.Key == "ollama" || app.Key == "vllm") && req.GPU != nil {
		gpuServiceName := appInstall.ServiceName
		imageType := "nvidia"
		if app.Key == "vllm" {
			imageType = req.GPUImageType
			if len(servicesMap) > 1 {
				gpuServiceName = "vllm"
				if _, ok := servicesMap[gpuServiceName]; !ok {
					gpuServiceName = "vllm-dspark"
				}
			}
		}
		service, ok := servicesMap[gpuServiceName].(map[string]interface{})
		if !ok {
			return nil, buserr.New("ErrFileParse")
		}
		if err = ApplyModelGPU(service, req.GPU, req.Params, imageType); err != nil {
			return
		}
	}

	composeByte, err = yaml.Marshal(composeMap)
	if err != nil {
		return
	}
	appInstall.DockerCompose = string(composeByte)

	if hostName, ok := req.Params["PANEL_DB_HOST"]; ok {
		database, _ := databaseRepo.Get(repo.WithByName(hostName.(string)))
		if !reflect.DeepEqual(database, model.Database{}) {
			req.Params["PANEL_DB_HOST"] = database.Address
			req.Params["PANEL_DB_PORT"] = database.Port
			req.Params["PANEL_DB_HOST_NAME"] = hostName
			req.Params["DATABASE_NAME"] = database.Name
		}
	}
	if app.Key == "openresty" {
		req.Params["CONTAINER_PACKAGE_URL"] = "http://archive.ubuntu.com/ubuntu/"
		req.Params["RESTY_ADD_PACKAGE_BUILDDEPS"] = ""
		req.Params["RESTY_CONFIG_OPTIONS_MORE"] = ""
	}
	if app.Key == "openresty" && (app.Resource == "remote" || app.Resource == "custom") && common.CompareVersion(appDetail.Version, "1.27") {
		if dir, ok := req.Params["WEBSITE_DIR"]; ok {
			siteDir := dir.(string)
			if siteDir == "" || !strings.HasPrefix(siteDir, "/") {
				siteDir = path.Join(global.Dir.DataDir, dir.(string))
			}
			req.Params["WEBSITE_DIR"] = siteDir
		}
	}
	paramByte, err = json.Marshal(req.Params)
	if err != nil {
		return
	}
	appInstall.Env = string(paramByte)
	appInstall.RestorePending = hooks != nil && hooks.RestorePending

	var maxSort int
	global.DB.Model(&model.AppInstall{}).Where("favorite = ?", false).Select("COALESCE(MAX(sort_order),0)").Scan(&maxSort)
	appInstall.SortOrder = maxSort + 1

	if err = appInstallRepo.Create(context.Background(), appInstall); err != nil {
		err = AppVersionUnavailableError(err)
		return
	}

	if hooks != nil && hooks.AfterCreate != nil {
		if err = hooks.AfterCreate(appInstall); err != nil {
			return
		}
	}
	if app.Key == "ollama" && appInstall.SyncModelAccount {
		if _, err = SyncLocalModelAccount(*appInstall, 0, modelAccountBaseURL, nil, false, true, nil); err != nil {
			appInstall.Status = constant.StatusInstallErr
			appInstall.Message = err.Error()
			_ = appInstallRepo.UpdateStatus(appInstall, false)
			return
		}
	}

	installTask, err := newAppInstanceTask(*appInstall, task.TaskInstall, req.TaskID)
	if err != nil {
		appInstall.Status = constant.StatusInstallErr
		appInstall.Message = err.Error()
		if saveErr := appInstallRepo.UpdateStatus(appInstall, false); saveErr != nil {
			err = fmt.Errorf("%w; save failed install status: %v", err, saveErr)
		}
		return
	}

	if err = createLink(context.Background(), installTask, app, appInstall, req.Params); err != nil {
		return
	}

	installApp := func(t *task.Task) (err error) {
		if err = copyData(t, app, appDetail, appInstall, req); err != nil {
			return err
		}
		if hooks != nil && hooks.AfterCopyData != nil {
			if err = hooks.AfterCopyData(appInstall); err != nil {
				return err
			}
		}
		if executeScript || req.UseLifecycleScripts {
			if err = runScript(t, appInstall, "init"); err != nil {
				return err
			}
		}
		if app.Key == "openresty" {
			if err = prepareAppInstallSiteDirectory(app, appDetail, req, t, hooks); err != nil {
				return err
			}
			if err = handleOpenrestyFile(appInstall); err != nil {
				return err
			}
		}
		var beforeStart func(*model.AppInstall, *task.Task) error
		if hooks != nil {
			beforeStart = hooks.BeforeStart
		}
		if err = upApp(t, appInstall, req.PullImage, req.UseLifecycleScripts, cluster && hooks == nil, beforeStart); err != nil {
			return err
		}
		if initializeReplication := appEditionHooks.InitializeMySQLReplication; initializeReplication != nil &&
			cluster && app.Key == constant.AppMysqlCluster && strings.HasSuffix(appInstall.Version, "-slave") {
			if err := initializeReplication(t.TaskCtx, *appInstall); err != nil {
				global.LOG.Warnf("configure replication reconnects for %s: %v", appInstall.Name, err)
			}
		}
		if hooks != nil && hooks.AfterStart != nil {
			if err := hooks.AfterStart(appInstall, t); err != nil {
				return err
			}
		}
		updateToolApp(appInstall)
		return nil
	}

	handleAppStatus := func(t *task.Task) {
		appInstall.Status = constant.StatusUpErr
		appInstall.Message = installTask.Task.ErrorMsg
		_ = appInstallRepo.UpdateStatus(appInstall, false)
	}

	installTimeout := time.Hour
	if app.Key == "ollama" || app.Key == "vllm" {
		installTimeout = 0
	}
	installTask.AddSubTaskWithOps(installTask.Name, installApp, handleAppStatus, 0, installTimeout)

	go func() {
		if hooks != nil && hooks.AfterFinish != nil {
			defer hooks.AfterFinish()
		}
		if taskErr := installTask.Execute(); taskErr != nil {
			appInstall.Status = constant.StatusInstallErr
			appInstall.Message = taskErr.Error()
			if strings.Contains(taskErr.Error(), "Timeout") && strings.Contains(taskErr.Error(), "Pulling") {
				appInstall.Message = buserr.New("PullImageTimeout").Error() + appInstall.Message
			}
			_ = appInstallRepo.UpdateStatus(appInstall, false)
		}
	}()

	return
}

func (a AppService) SyncAppListFromLocal(TaskID string) {
	var (
		err        error
		dirEntries []os.DirEntry
		localApps  []model.App
	)

	syncTask, err := task.NewTaskWithOps(i18n.GetMsgByKey("LocalApp"), task.TaskSync, task.TaskScopeAppStore, TaskID, 0)
	if err != nil {
		global.LOG.Errorf("Create sync task failed %v", err)
		return
	}

	syncTask.AddSubTask(task.GetTaskName(i18n.GetMsgByKey("LocalApp"), task.TaskSync, task.TaskScopeAppStore), func(t *task.Task) (err error) {
		fileOp := files.NewFileOp()
		localAppDir := global.Dir.LocalAppResourceDir
		if !fileOp.Stat(localAppDir) {
			return nil
		}
		dirEntries, err = os.ReadDir(localAppDir)
		if err != nil {
			return
		}
		for _, dirEntry := range dirEntries {
			if dirEntry.IsDir() {
				appDir := filepath.Join(localAppDir, dirEntry.Name())
				appDirEntries, err := os.ReadDir(appDir)
				if err != nil {
					t.Log(i18n.GetWithNameAndErr("ErrAppDirNull", dirEntry.Name(), err))
					continue
				}
				app, err := handleLocalApp(appDir)
				if err != nil {
					t.Log(i18n.GetWithNameAndErr("LocalAppErr", dirEntry.Name(), err))
					continue
				}
				var appDetails []model.AppDetail
				for _, appDirEntry := range appDirEntries {
					if appDirEntry.IsDir() {
						appDetail := model.AppDetail{
							Version: appDirEntry.Name(),
							Status:  constant.AppNormal,
						}
						versionDir := filepath.Join(appDir, appDirEntry.Name())
						if err = handleLocalAppDetail(versionDir, &appDetail); err != nil {
							t.Log(i18n.GetMsgWithMap("LocalAppVersionErr", map[string]interface{}{"name": app.Name, "version": appDetail.Version, "err": err.Error()}))
							continue
						}
						appDetails = append(appDetails, appDetail)
					}
				}
				if len(appDetails) > 0 {
					app.Details = appDetails
					localApps = append(localApps, *app)
				} else {
					t.Log(i18n.GetWithName("LocalAppVersionNull", app.Name))
				}
			}
		}

		var (
			newApps    []model.App
			deleteApps []model.App
			updateApps []model.App
			oldAppIds  []uint

			deleteAppIds     []uint
			deleteAppDetails []model.AppDetail
			newAppDetails    []model.AppDetail
			updateDetails    []model.AppDetail

			appTags []*model.AppTag
		)

		oldApps, _ := appRepo.GetBy(appRepo.WithResource(constant.AppResourceLocal))
		apps := make(map[string]model.App, len(oldApps))
		for _, old := range oldApps {
			old.Status = constant.AppTakeDown
			apps[old.Key] = old
		}
		for _, app := range localApps {
			if oldApp, ok := apps[app.Key]; ok {
				app.ID = oldApp.ID
				appDetails := make(map[string]model.AppDetail, len(oldApp.Details))
				for _, old := range oldApp.Details {
					old.Status = constant.AppTakeDown
					appDetails[old.Version] = old
				}
				for i, newDetail := range app.Details {
					version := newDetail.Version
					newDetail.Status = constant.AppNormal
					newDetail.AppId = app.ID
					oldDetail, exist := appDetails[version]
					if exist {
						newDetail.ID = oldDetail.ID
						delete(appDetails, version)
					}
					app.Details[i] = newDetail
				}
				for _, v := range appDetails {
					app.Details = append(app.Details, v)
				}
			}
			app.TagsKey = append(app.TagsKey, constant.AppResourceLocal)
			apps[app.Key] = app
		}

		for _, app := range apps {
			if app.ID == 0 {
				newApps = append(newApps, app)
			} else {
				oldAppIds = append(oldAppIds, app.ID)
				if app.Status == constant.AppTakeDown {
					installs, _ := appInstallRepo.ListBy(context.Background(), appInstallRepo.WithAppId(app.ID))
					if len(installs) > 0 {
						updateApps = append(updateApps, app)
						continue
					}
					deleteAppIds = append(deleteAppIds, app.ID)
					deleteApps = append(deleteApps, app)
					deleteAppDetails = append(deleteAppDetails, app.Details...)
				} else {
					updateApps = append(updateApps, app)
				}
			}

		}

		tags, _ := tagRepo.All()
		tagMap := make(map[string]uint, len(tags))
		for _, tag := range tags {
			tagMap[tag.Key] = tag.ID
		}

		tx, ctx := getTxAndContext()
		defer tx.Rollback()
		if len(newApps) > 0 {
			if err = appRepo.BatchCreate(ctx, newApps); err != nil {
				return
			}
		}
		for _, update := range updateApps {
			if err = appRepo.Save(ctx, &update); err != nil {
				return
			}
		}
		if len(deleteApps) > 0 {
			if err = appRepo.BatchDelete(ctx, deleteApps); err != nil {
				return
			}
			if err = appDetailRepo.DeleteByAppIds(ctx, deleteAppIds); err != nil {
				return
			}
		}

		if err = appTagRepo.DeleteByAppIds(ctx, oldAppIds); err != nil {
			return
		}
		for _, newApp := range newApps {
			if newApp.ID > 0 {
				for _, detail := range newApp.Details {
					detail.AppId = newApp.ID
					newAppDetails = append(newAppDetails, detail)
				}
			}
		}
		for _, update := range updateApps {
			for _, detail := range update.Details {
				if detail.ID == 0 {
					detail.AppId = update.ID
					newAppDetails = append(newAppDetails, detail)
				} else {
					if detail.Status == constant.AppNormal {
						updateDetails = append(updateDetails, detail)
					} else {
						deleteAppDetails = append(deleteAppDetails, detail)
					}
				}
			}
		}

		allApps := append(newApps, updateApps...)
		for _, app := range allApps {
			for _, t := range app.TagsKey {
				tagId, ok := tagMap[t]
				if ok {
					appTags = append(appTags, &model.AppTag{
						AppId: app.ID,
						TagId: tagId,
					})
				}
			}
		}

		if len(newAppDetails) > 0 {
			if err = appDetailRepo.BatchCreate(ctx, newAppDetails); err != nil {
				return
			}
		}

		for _, updateAppDetail := range updateDetails {
			if err = appDetailRepo.Update(ctx, updateAppDetail); err != nil {
				return
			}
		}

		if len(deleteAppDetails) > 0 {
			if err = appDetailRepo.BatchDelete(ctx, deleteAppDetails); err != nil {
				return
			}
		}

		if len(oldAppIds) > 0 {
			if err = appTagRepo.DeleteByAppIds(ctx, oldAppIds); err != nil {
				return
			}
		}

		if len(appTags) > 0 {
			if err = appTagRepo.BatchCreate(ctx, appTags); err != nil {
				return
			}
		}
		tx.Commit()
		global.LOG.Infof("Synchronization of local applications completed")
		return nil
	}, nil)
	go func() {
		_ = syncTask.Execute()
	}()
}

func (a AppService) GetAppUpdate() (*response.AppUpdateRes, error) {
	res := &response.AppUpdateRes{
		CanUpdate: false,
	}
	mysql, _ := appRepo.GetFirst(appRepo.WithKey("mysql"))
	if !mysql.BatchInstallSupport {
		res.CanUpdate = true
		return res, nil
	}

	versionUrl := fmt.Sprintf("%s/%s/1panel.json.version.txt", global.AppRepoURL(), global.CONF.Base.Mode)
	_, versionRes, err := req_helper.HandleRequest(versionUrl, http.MethodGet, constant.TimeOut20s, req_helper.WithAppStoreUserAgent)
	if err != nil {
		return nil, err
	}
	lastModifiedStr := string(versionRes)
	lastModified, err := strconv.Atoi(lastModifiedStr)
	if err != nil {
		return nil, err
	}
	setting, err := NewISettingService().GetSettingInfo()
	if err != nil {
		return nil, err
	}
	if setting.AppStoreSyncStatus == constant.StatusSyncing {
		res.IsSyncing = true
		return res, nil
	}

	appStoreLastModified, _ := strconv.Atoi(setting.AppStoreLastModified)
	res.AppStoreLastModified = appStoreLastModified
	if setting.AppStoreLastModified == "" || lastModified != appStoreLastModified {
		res.CanUpdate = true
		return res, err
	}
	list, err := readAppList()
	if err != nil || list.LastModified != lastModified {
		list, err = getAppList()
	}
	if err != nil {
		return res, err
	}
	if list.Extra.Version != "" && setting.SystemVersion != list.Extra.Version && !common.CompareVersion(setting.SystemVersion, list.Extra.Version) {
		global.LOG.Errorf("The current version %s is too low to synchronize with the App Store. The minimum required version is %s", setting.SystemVersion, list.Extra.Version)
		return nil, buserr.New("ErrVersionTooLow")
	}
	res.AppList = list
	return res, nil
}

func getAppFromRepo(downloadPath string) error {
	downloadUrl := downloadPath
	global.LOG.Infof("[AppStore] download file from %s", downloadUrl)
	fileOp := files.NewFileOp()
	packagePath := filepath.Join(global.Dir.ResourceDir, filepath.Base(downloadUrl))
	if err := files.DownloadFileWithProxy(downloadUrl, packagePath, req_helper.WithAppStoreUserAgent); err != nil {
		return err
	}

	if err := fileOp.Decompress(context.Background(), packagePath, global.Dir.ResourceDir, files.SdkZip, ""); err != nil {
		return err
	}
	defer func() {
		_ = fileOp.DeleteFile(packagePath)
	}()
	return nil
}

func getAppList() (*dto.AppList, error) {
	if err := getAppFromRepo(fmt.Sprintf("%s/%s/1panel.json.zip", global.AppRepoURL(), global.CONF.Base.Mode)); err != nil {
		return nil, err
	}
	return readAppList()
}

func readAppList() (*dto.AppList, error) {
	listFile := filepath.Join(global.Dir.ResourceDir, "1panel.json")
	data, err := os.ReadFile(listFile)
	if err != nil {
		return nil, err
	}
	list := &dto.AppList{}
	if err = json.Unmarshal(data, list); err != nil {
		return nil, err
	}

	return list, nil
}

func deleteCustomApp() {
	installs, err := appInstallRepo.ListBy(context.Background())
	if err != nil {
		global.LOG.Errorf("[AppStore] deleteCustomApp: failed to list installs, skipping: %v", err)
		return
	}
	var appIDS []uint
	for _, install := range installs {
		appIDS = append(appIDS, install.AppId)
	}
	var ops []repo.DBOption
	if len(appIDS) > 0 {
		ops = append(ops, repo.WithByIDNotIn(appIDS))
	}
	apps, err := appRepo.GetBy(ops...)
	if err != nil {
		global.LOG.Errorf("[AppStore] deleteCustomApp: failed to get apps, skipping: %v", err)
		return
	}
	var deleteIDS []uint
	for _, app := range apps {
		if app.Resource == constant.AppResourceCustom {
			deleteIDS = append(deleteIDS, app.ID)
		}
	}
	if len(deleteIDS) == 0 {
		return
	}
	if err = appRepo.DeleteByIDs(context.Background(), deleteIDS); err != nil {
		global.LOG.Errorf("[AppStore] deleteCustomApp: failed to delete apps: %v", err)
	}
	if err = appDetailRepo.DeleteByAppIds(context.Background(), deleteIDS); err != nil {
		global.LOG.Errorf("[AppStore] deleteCustomApp: failed to delete app details: %v", err)
	}
}

func (a AppService) SyncAppListFromRemote(taskID string) (err error) {
	if xpack.MultiNodeProvider.IsUseCustomApp() {
		return nil
	}

	appStoreSyncMu.Lock()
	global.LOG.Info("[AppStore] sync app from remote task create start")
	if appStoreSyncing {
		appStoreSyncMu.Unlock()
		global.LOG.Info("[AppStore] sync already in progress, skipping")
		return nil
	}
	appStoreSyncing = true
	appStoreSyncMu.Unlock()

	syncTask, err := task.NewTaskWithOps(i18n.GetMsgByKey("App"), task.TaskSync, task.TaskScopeAppStore, taskID, 0)
	if err != nil {
		appStoreSyncMu.Lock()
		appStoreSyncing = false
		appStoreSyncMu.Unlock()
		return err
	}

	var sharedCtx *appSyncContext

	syncTask.AddSubTask(task.GetTaskName(i18n.GetMsgByKey("App"), task.TaskSync, task.TaskScopeAppStore), a.createSyncAppStoreTask(&sharedCtx), nil)
	syncTask.AddSubTask(i18n.GetMsgByKey("SyncAppDetail"), a.createSyncAppStoreMetaTask(&sharedCtx), nil)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				global.LOG.Errorf("[AppStore] sync goroutine recovered from panic: %v", r)
				if updateErr := NewISettingService().Update("AppStoreSyncStatus", constant.StatusError); updateErr != nil {
					global.LOG.Warnf("[AppStore] failed to update sync status after panic: %v", updateErr)
				}
			}
			appStoreSyncMu.Lock()
			appStoreSyncing = false
			appStoreSyncMu.Unlock()
		}()
		if err := syncTask.Execute(); err != nil {
			if updateErr := NewISettingService().Update("AppStoreLastModified", "0"); updateErr != nil {
				global.LOG.Warnf("[AppStore] failed to reset last modified: %v", updateErr)
			}
			if updateErr := NewISettingService().Update("AppStoreSyncStatus", constant.StatusError); updateErr != nil {
				global.LOG.Warnf("[AppStore] failed to update sync status to error: %v", updateErr)
			}
			return
		}
	}()

	global.LOG.Info("[AppStore] sync app from remote task create ok")
	return nil
}

func (a AppService) GetAppIcon(key string) ([]byte, string, string, error) {
	app, err := appRepo.GetFirst(appRepo.WithKey(key))
	if err != nil {
		return nil, "", "", err
	}

	if appicon.IsRemoteURL(app.Icon) {
		return nil, app.Icon, "", nil
	}

	if appicon.IsIconFile(app.Icon) {
		fileName, etag := appicon.ParseIconField(app.Icon)
		iconBytes, err := appicon.ReadIconFile(fileName)
		if err != nil {
			global.LOG.Warnf("[AppIcon] read icon file failed key=%s, file=%s, err=%v", key, fileName, err)
			return nil, "", "", nil
		}
		return iconBytes, fileName, etag, nil
	}

	iconBytes, err := base64.StdEncoding.DecodeString(app.Icon)
	if err != nil {
		global.LOG.Warnf("[AppIcon] decode base64 icon failed key=%s, err=%v", key, err)
		return nil, "", "", nil
	}
	return iconBytes, "", "", nil
}
