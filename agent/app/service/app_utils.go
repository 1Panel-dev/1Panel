package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/api/v2/helper"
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
	vllmTools "github.com/1Panel-dev/1Panel/agent/utils/ai_tools/vllm"
	"github.com/1Panel-dev/1Panel/agent/utils/appicon"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
	"github.com/1Panel-dev/1Panel/agent/utils/compose"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/1Panel-dev/1Panel/agent/utils/env"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx/parser"
	"github.com/1Panel-dev/1Panel/agent/utils/re"
	"github.com/1Panel-dev/1Panel/agent/utils/req_helper"
	"github.com/1Panel-dev/1Panel/agent/utils/xpack"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/errdefs"
	"github.com/pkg/errors"
	"github.com/sirupsen/logrus"
	"github.com/subosito/gotenv"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
)

type DatabaseOp string

var (
	Add    DatabaseOp = "add"
	Delete DatabaseOp = "delete"
)

type ClusterPortConflict struct {
	Port          int    `json:"port"`
	AppInstallIDs []uint `json:"appInstallIDs"`
}

func (e *ClusterPortConflict) Error() string {
	return buserr.WithDetail("ErrPortInUsed", e.Port, nil).Error()
}

func checkPort(key string, params map[string]interface{}, cluster bool) (int, error) {
	port, ok := params[key]
	if ok {
		portN := 0
		var err error
		switch p := port.(type) {
		case string:
			portN, err = strconv.Atoi(p)
			if err != nil {
				return portN, nil
			}
		case float64:
			portN = int(math.Ceil(p))
		case int:
			portN = p
		}

		oldInstalled, _ := appInstallRepo.ListBy(context.Background(), appInstallRepo.WithPort(portN))
		if len(oldInstalled) > 0 {
			if cluster && portN > 0 && portN <= 65535 {
				conflict := &ClusterPortConflict{Port: portN, AppInstallIDs: make([]uint, 0, len(oldInstalled))}
				for _, install := range oldInstalled {
					conflict.AppInstallIDs = append(conflict.AppInstallIDs, install.ID)
				}
				return portN, conflict
			}
			var apps []string
			for _, install := range oldInstalled {
				apps = append(apps, install.App.Name)
			}
			return portN, buserr.WithMap("ErrPortInOtherApp", map[string]interface{}{"port": portN, "apps": apps}, nil)
		}
		if common.ScanPort(portN) {
			return portN, buserr.WithDetail("ErrPortInUsed", portN, nil)
		} else {
			return portN, nil
		}
	}
	return 0, nil
}

func isPortInUse(port int, protocol string) bool {
	return common.ScanPortWithProto(port, normalizeComposeProtocol(protocol))
}

func checkPortExist(port int) error {
	return checkPortExistWithProtocol(port, "")
}

func checkPortExistWithProtocol(port int, protocol string) error {
	errMap := make(map[string]interface{})
	errMap["port"] = port
	appInstall, _ := appInstallRepo.GetFirst(appInstallRepo.WithPort(port))
	if appInstall.ID > 0 {
		errMap["type"] = i18n.GetMsgByKey("TYPE_APP")
		errMap["name"] = appInstall.Name
		return buserr.WithMap("ErrPortExist", errMap, nil)
	}
	runtime, _ := runtimeRepo.GetFirst(context.Background(), runtimeRepo.WithPort(port))
	if runtime != nil {
		errMap["type"] = i18n.GetMsgByKey("TYPE_RUNTIME")
		errMap["name"] = runtime.Name
		return buserr.WithMap("ErrPortExist", errMap, nil)
	}
	domain, _ := websiteDomainRepo.GetFirst(websiteDomainRepo.WithPort(port))
	if domain.ID > 0 {
		errMap["type"] = i18n.GetMsgByKey("TYPE_DOMAIN")
		errMap["name"] = domain.Domain
		return buserr.WithMap("ErrPortExist", errMap, nil)
	}
	if isPortInUse(port, protocol) {
		return buserr.WithDetail("ErrPortInUsed", port, nil)
	}
	return nil
}

var DatabaseKeys = map[string]uint{
	constant.AppMysql:             3306,
	constant.AppMariaDB:           3306,
	constant.AppPostgresql:        5432,
	constant.AppPgvector:          5432,
	constant.AppPostgres:          5432,
	constant.AppMongodb:           27017,
	constant.AppRedis:             6379,
	constant.AppMemcached:         11211,
	constant.AppMysqlCluster:      3306,
	constant.AppPostgresqlCluster: 5432,
	constant.AppRedisCluster:      6379,
}

var ToolKeys = map[string]uint{
	"minio": 9001,
}

func CreateDB(ctx context.Context, app model.App, appInstall *model.AppInstall, params map[string]interface{}) error {
	database := &model.Database{
		AppInstallID: appInstall.ID,
		Name:         appInstall.Name,
		Type:         app.Key,
		Version:      appInstall.Version,
		From:         "local",
		Address:      appInstall.ServiceName,
		Port:         DatabaseKeys[app.Key],
	}
	detail, err := appDetailRepo.GetFirst(repo.WithByID(appInstall.AppDetailId))
	if err != nil {
		return err
	}
	formFields := &dto.AppForm{}
	if err := json.Unmarshal([]byte(detail.Params), formFields); err != nil {
		return err
	}
	for _, form := range formFields.FormFields {
		if form.EnvKey == "PANEL_APP_PORT_HTTP" {
			portFloat, ok := form.Default.(float64)
			if ok {
				database.Port = uint(int(portFloat))
			}
			break
		}
	}

	switch app.Key {
	case constant.AppMysql, constant.AppMariaDB, constant.AppPostgresql, constant.AppPgvector, constant.AppMongodb, constant.AppMysqlCluster, constant.AppPostgresqlCluster:
		if password, ok := params["PANEL_DB_ROOT_PASSWORD"]; ok {
			if password != "" {
				database.Password = password.(string)
				if app.Key == "mysql" || app.Key == "mariadb" || app.Key == constant.AppMysqlCluster {
					database.Username = "root"
				}
				if rootUser, ok := params["PANEL_DB_ROOT_USER"]; ok {
					database.Username = rootUser.(string)
				}
				authParam := dto.AuthParam{
					RootPassword: password.(string),
					RootUser:     database.Username,
				}
				authByte, err := json.Marshal(authParam)
				if err != nil {
					return err
				}
				appInstall.Param = string(authByte)

			}
		}
	case constant.AppRedis, constant.AppRedisCluster:
		if password, ok := params["PANEL_REDIS_ROOT_PASSWORD"]; ok {
			authParam := dto.RedisAuthParam{
				RootPassword: "",
			}
			if password != "" {
				authParam.RootPassword = password.(string)
				database.Password = password.(string)
			}
			authByte, err := json.Marshal(authParam)
			if err != nil {
				return err
			}
			appInstall.Param = string(authByte)
		}
	}
	return databaseRepo.Create(ctx, database)
}

func createLink(ctx context.Context, installTask *task.Task, app model.App, appInstall *model.AppInstall, params map[string]interface{}) error {
	deleteAppLink := func(t *task.Task) {
		del := dto.DelAppLink{
			Ctx:         ctx,
			Install:     appInstall,
			ForceDelete: true,
		}
		_ = deleteLink(del)
	}
	if DatabaseKeys[app.Key] > 0 {
		handleDataBaseApp := func(task *task.Task) error {
			return CreateDB(ctx, app, appInstall, params)
		}
		installTask.AddSubTask(i18n.GetMsgByKey("HandleDatabaseApp"), handleDataBaseApp, deleteAppLink)
	}
	if ToolKeys[app.Key] > 0 {
		if app.Key == "minio" {
			authParam := dto.MinioAuthParam{}
			if password, ok := params["PANEL_MINIO_ROOT_PASSWORD"]; ok {
				authParam.RootPassword = password.(string)
			}
			if rootUser, ok := params["PANEL_MINIO_ROOT_USER"]; ok {
				authParam.RootUser = rootUser.(string)
			}
			authByte, err := json.Marshal(authParam)
			if err != nil {
				return err
			}
			appInstall.Param = string(authByte)
		}
	}

	var dbConfig dto.AppDatabase
	if app.Type == "website" || app.Type == "tool" {
		paramByte, err := json.Marshal(params)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(paramByte, &dbConfig); err != nil {
			return err
		}
	}

	if !reflect.DeepEqual(dbConfig, dto.AppDatabase{}) && dbConfig.ServiceName != "" {
		createAppDataBase := func(rootTask *task.Task) error {
			hostName := params["PANEL_DB_HOST_NAME"]
			if hostName == nil || hostName.(string) == "" {
				return nil
			}
			database, _ := databaseRepo.Get(repo.WithByName(hostName.(string)))
			if database.ID == 0 {
				return nil
			}
			var resourceId uint
			if dbConfig.DbName != "" && dbConfig.DbUser != "" && dbConfig.Password != "" {
				switch database.Type {
				case constant.AppPostgresql, constant.AppPgvector, constant.AppPostgres, constant.AppPostgresqlCluster:
					oldPostgresqlDb, err := postgresqlRepo.Get(repo.WithByName(dbConfig.DbName), postgresqlRepo.WithByPostgresqlName(database.Name), repo.WithByFrom(database.From))
					if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
						return err
					}
					resourceId = oldPostgresqlDb.ID
					if oldPostgresqlDb.ID > 0 {
						if err := ensureAppPostgresqlDBUser(database, dbConfig); err != nil {
							return err
						}
					} else {
						var createPostgresql dto.PostgresqlDBCreate
						createPostgresql.Name = dbConfig.DbName
						createPostgresql.Username = dbConfig.DbUser
						createPostgresql.Database = database.Name
						createPostgresql.Format = "UTF8"
						createPostgresql.Password = dbConfig.Password
						createPostgresql.From = database.From
						createPostgresql.SuperUser = true
						pgdb, err := NewIPostgresqlService().Create(ctx, createPostgresql)
						if err != nil {
							return err
						}
						resourceId = pgdb.ID
					}
				case constant.AppMysql, constant.AppMariaDB, constant.AppMysqlCluster:
					oldMysqlDb, _ := mysqlRepo.Get(repo.WithByName(dbConfig.DbName), repo.WithByFrom(constant.ResourceLocal))
					if oldMysqlDb.ID == 0 {
						oldMysqlDb, _ = mysqlRepo.Get(repo.WithByName(dbConfig.DbName), mysqlRepo.WithByMysqlName(dbConfig.DatabaseName), repo.WithByFrom(constant.AppResourceRemote))
					}
					resourceId = oldMysqlDb.ID
					if oldMysqlDb.ID > 0 {
						if err := ensureAppMysqlDBUser(database, dbConfig); err != nil {
							return err
						}
					} else {
						var createMysql dto.MysqlDBCreate
						createMysql.Name = dbConfig.DbName
						createMysql.Username = dbConfig.DbUser
						createMysql.Database = database.Name
						createMysql.Format = dbConfig.Format
						createMysql.Permission = "%"
						createMysql.Password = dbConfig.Password
						createMysql.From = database.From
						createMysql.Collation = dbConfig.Collation
						mysqldb, err := NewIMysqlService().Create(ctx, createMysql)
						if err != nil {
							return err
						}
						resourceId = mysqldb.ID
					}
				}
			}
			var installResource model.AppInstallResource
			installResource.ResourceId = resourceId
			installResource.AppInstallId = appInstall.ID
			if database.AppInstallID > 0 {
				installResource.LinkId = database.AppInstallID
			} else {
				installResource.LinkId = database.ID
			}
			installResource.Key = database.Type
			installResource.From = database.From
			return appInstallResourceRepo.Create(ctx, &installResource)
		}
		installTask.AddSubTask(task.GetTaskName(dbConfig.DbName, task.TaskCreate, task.TaskScopeDatabase), createAppDataBase, deleteAppLink)
	}
	return nil
}

func deleteAppInstall(deleteReq request.AppInstallDelete) error {
	install := deleteReq.Install
	op := files.NewFileOp()
	appDir := install.GetPath()

	uninstallTask, err := task.NewTaskWithOps(install.Name, task.TaskUninstall, task.TaskScopeApp, deleteReq.TaskID, install.ID)
	if err != nil {
		return err
	}

	uninstall := func(t *task.Task) error {
		install.Status = constant.StatusUninstalling
		_ = appInstallRepo.Save(context.Background(), &install)
		dir, _ := os.Stat(appDir)
		if dir != nil {
			logStr := i18n.GetMsgByKey("Stop") + i18n.GetMsgByKey("App")
			t.Log(logStr)
			cleanupFailed := false

			if deleteReq.UseLifecycleScripts {
				if scriptErr := runScript(t, &install, "uninstall"); scriptErr != nil {
					cleanupFailed = true
					if !deleteReq.ForceDelete {
						return scriptErr
					}
				}
			} else {
				out, downErr := compose.Down(install.GetComposePath())
				if downErr != nil {
					cleanupFailed = true
					if !deleteReq.ForceDelete {
						return handleErr(install, downErr, out)
					}
				}
				if scriptErr := runScript(t, &install, "uninstall"); scriptErr != nil {
					cleanupFailed = true
					if !deleteReq.ForceDelete {
						if !constant.IsClusterApp(install.App.Key) || guardClusterStart(install) == nil {
							_, _ = compose.Up(install.GetComposePath())
						}
						return scriptErr
					}
				}
			}
			if !cleanupFailed {
				t.LogSuccess(logStr)
			}
			if deleteReq.DeleteImage {
				if constant.IsClusterApp(install.App.Key) {
					if !cleanupFailed {
						if err := deleteClusterUninstallImages(t, install); err != nil {
							t.LogFailedWithOps(task.TaskDelete, i18n.GetMsgByKey("Image"), err)
						}
					}
				} else {
					content, err := op.GetContent(install.GetEnvPath())
					if err != nil {
						return err
					}
					if err := deleteAppImagesByCompose(t, content, []byte(install.DockerCompose), nil); err != nil {
						return err
					}
				}
			}
		}
		if install.App.Key == "ollama" {
			ollamaModelMu.Lock()
			defer ollamaModelMu.Unlock()
		}
		tx, ctx := helper.GetTxAndContext()
		defer tx.Rollback()
		if err = appInstallRepo.Delete(ctx, install); err != nil {
			return err
		}
		appKey := install.App.Key
		if appKey == "ollama" {
			remaining, listErr := appInstallRepo.ListBy(ctx, appInstallRepo.WithAppId(install.AppId))
			if listErr != nil {
				return listErr
			}
			if len(remaining) == 0 {
				if err = aiRepo.DeleteAll(ctx); err != nil {
					return err
				}
			}
		}
		if isAgentAppKey(appKey) {
			_ = agentRepo.DeleteByAppInstallIDWithCtx(ctx, install.ID)
		}

		resources, _ := appInstallResourceRepo.GetBy(appInstallResourceRepo.WithAppInstallId(install.ID))
		if len(resources) > 0 {
			if deleteReq.DeleteDB {
				del := dto.DelAppLink{
					Ctx:         ctx,
					Install:     &install,
					ForceDelete: deleteReq.ForceDelete,
					Task:        uninstallTask,
				}
				t.LogWithOps(task.TaskDelete, i18n.GetMsgByKey("Database"))
				if err = deleteLink(del); err != nil {
					t.LogFailedWithOps(task.TaskDelete, i18n.GetMsgByKey("Database"), err)
					if !deleteReq.ForceDelete {
						return err
					}
				}
				t.LogSuccessWithOps(task.TaskDelete, i18n.GetMsgByKey("Database"))
			} else {
				_ = appInstallResourceRepo.DeleteBy(ctx, appInstallResourceRepo.WithAppInstallId(install.ID))
			}
		}

		switch install.App.Key {
		case constant.AppMysql, constant.AppMariaDB, constant.AppMysqlCluster:
			if err = databaseUserGrantRepo.DeleteBy(
				ctx,
				repo.WithByType(install.App.Key),
				databaseUserGrantRepo.WithByDatabase(install.Name),
			); err != nil {
				return err
			}
			if err = databaseUserRepo.DeleteBy(
				ctx,
				repo.WithByType(install.App.Key),
				databaseUserRepo.WithByDatabase(install.Name),
			); err != nil {
				return err
			}
			_ = mysqlRepo.Delete(ctx, mysqlRepo.WithByMysqlName(install.Name))
		case constant.AppMongodb:
			_ = mongodbRepo.Delete(ctx, mongodbRepo.WithByMongodbName(install.Name))
		case constant.AppPostgresql, constant.AppPgvector, constant.AppPostgresqlCluster:
			if err := repo.DeleteInstalledPostgresqlRecords(ctx, install); err != nil {
				return err
			}
		}
		if DatabaseKeys[install.App.Key] > 0 {
			if err := databaseRepo.Delete(ctx, databaseRepo.WithAppInstallID(install.ID)); err != nil {
				return err
			}
		}

		_ = backupRepo.DeleteRecord(ctx, repo.WithByType("app"), repo.WithByName(install.App.Key), repo.WithByDetailName(install.Name))
		uploadDir := path.Join(global.Dir.BaseDir, fmt.Sprintf("1panel/uploads/app/%s/%s", install.App.Key, install.Name))
		if _, err := os.Stat(uploadDir); err == nil {
			_ = os.RemoveAll(uploadDir)
		}
		if deleteReq.DeleteBackup {
			backupDir := path.Join(global.Dir.LocalBackupDir, fmt.Sprintf("app/%s/%s", install.App.Key, install.Name))
			if _, err = os.Stat(backupDir); err == nil {
				t.LogWithOps(task.TaskDelete, i18n.GetMsgByKey("TaskBackup"))
				_ = os.RemoveAll(backupDir)
				t.LogSuccessWithOps(task.TaskDelete, i18n.GetMsgByKey("TaskBackup"))
			}
		}
		_ = op.DeleteDir(appDir)
		parentDir := filepath.Dir(appDir)
		entries, err := os.ReadDir(parentDir)
		if err == nil && len(entries) == 0 {
			_ = op.DeleteDir(parentDir)
		}
		if err := tx.Commit().Error; err != nil {
			return err
		}
		if install.App.Key == "ollama" || install.App.Key == "vllm" {
			CleanupLocalModelAccount(install.ID)
		}
		if install.App.Key == "vllm" && global.CleanupVLLMMonitor != nil {
			if err := global.CleanupVLLMMonitor(install.ID); err != nil {
				global.LOG.Errorf("Remove vLLM monitoring database for %d failed: %v", install.ID, err)
			}
		}

		existApps, _ := appInstallRepo.ListBy(context.Background(), appInstallRepo.WithAppId(install.AppId))
		if len(existApps) == 0 {
			_ = appIgnoreUpgradeRepo.Delete(appIgnoreUpgradeRepo.WithAppID(install.AppId))
		}
		return nil
	}
	uninstallTimeout := 30 * time.Minute
	if install.App.Key == "ollama" || install.App.Key == "vllm" {
		uninstallTimeout = 0
	}
	uninstallTask.AddSubTaskWithOps(task.GetTaskName(install.Name, task.TaskUninstall, task.TaskScopeApp), uninstall, nil, 0, uninstallTimeout)
	go func() {
		if err := uninstallTask.Execute(); err != nil {
			install.Status = constant.StatusError
			install.Message = err.Error()
			_ = appInstallRepo.Save(context.Background(), &install)
		}
	}()
	return nil
}

type appImageID struct {
	name string
	id   string
}

func deleteClusterUninstallImages(t *task.Task, install model.AppInstall) error {
	envContent, err := os.ReadFile(install.GetEnvPath())
	if err != nil {
		return err
	}
	images, err := docker.GetImagesFromDockerCompose(envContent, []byte(install.DockerCompose))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(t.TaskCtx, time.Minute)
	defer cancel()
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return err
	}
	defer cli.Close()

	names := make(map[string]string, len(images))
	ids := make([]string, 0, len(images))
	for _, name := range images {
		img, err := cli.ImageInspect(ctx, name)
		if errdefs.IsNotFound(err) {
			continue
		}
		if err != nil {
			t.LogFailedWithErr(name, err)
			continue
		}
		if _, seen := names[img.ID]; img.ID == "" || seen {
			continue
		}
		names[img.ID] = name
		ids = append(ids, img.ID)
	}

	results, err := RemoveUnusedAppImages(ctx, cli, ids)
	for _, result := range results {
		name := names[result.ID]
		switch {
		case result.InUse:
			t.Logf("[%s] %s", name, i18n.GetMsgByKey("TaskClusterImageInUse"))
		case result.Err != nil:
			t.LogFailedWithOps(task.TaskDelete, name, result.Err)
		default:
			t.LogSuccessWithOps(task.TaskDelete, name)
		}
	}
	return err
}

type appImageCleanupClient interface {
	ContainerList(context.Context, container.ListOptions) ([]container.Summary, error)
	ImageRemove(context.Context, string, image.RemoveOptions) ([]image.DeleteResponse, error)
}

type AppImageRemoval struct {
	ID    string
	InUse bool
	Err   error
}

// RemoveUnusedAppImages retains any image referenced by a running or stopped container.
func RemoveUnusedAppImages(ctx context.Context, cli appImageCleanupClient, imageIDs []string) ([]AppImageRemoval, error) {
	if len(imageIDs) == 0 {
		return nil, nil
	}
	listOptions := container.ListOptions{All: true}
	containers, err := cli.ContainerList(ctx, listOptions)
	if err != nil {
		return nil, err
	}
	referenced := make(map[string]bool, len(containers))
	for _, item := range containers {
		referenced[item.ImageID] = true
	}
	results := make([]AppImageRemoval, 0, len(imageIDs))
	for _, id := range imageIDs {
		if err := ctx.Err(); err != nil {
			return results, err
		}
		if referenced[id] {
			results = append(results, AppImageRemoval{ID: id, InUse: true})
			continue
		}
		_, err := cli.ImageRemove(ctx, id, image.RemoveOptions{Force: false})
		if errdefs.IsConflict(err) {
			current, listErr := cli.ContainerList(ctx, listOptions)
			if listErr == nil && slices.ContainsFunc(current, func(item container.Summary) bool { return item.ImageID == id }) {
				results = append(results, AppImageRemoval{ID: id, InUse: true})
				continue
			}
		}
		if errdefs.IsNotFound(err) {
			err = nil
		}
		results = append(results, AppImageRemoval{ID: id, Err: err})
	}
	return results, nil
}

func getAppImageIDsByCompose(client docker.Client, envContent, composeContent []byte) ([]appImageID, error) {
	images, err := docker.GetImagesFromDockerCompose(envContent, composeContent)
	if err != nil {
		return nil, err
	}
	imageIDs := make([]appImageID, 0, len(images))
	for _, image := range images {
		imageID, err := client.GetImageIDByName(image)
		if err == nil && imageID != "" {
			imageIDs = append(imageIDs, appImageID{name: image, id: imageID})
		}
	}
	return imageIDs, nil
}

func deleteAppImagesByCompose(t *task.Task, envContent, composeContent []byte, excludeImages []string) error {
	client, err := docker.NewClient()
	if err != nil {
		return err
	}
	defer client.Close()

	imageIDs, err := getAppImageIDsByCompose(client, envContent, composeContent)
	if err != nil {
		return err
	}
	return deleteAppImagesByIDs(t, client, imageIDs, excludeImages)
}

func deleteAppImagesByIDs(t *task.Task, client docker.Client, imageIDs []appImageID, excludeImages []string) error {
	delImageStr := i18n.GetMsgByKey("TaskDelete") + i18n.GetMsgByKey("Image")
	excludeImageIDs := make(map[string]struct{}, len(excludeImages))
	for _, image := range excludeImages {
		imageID, err := client.GetImageIDByName(image)
		if err == nil && imageID != "" {
			excludeImageIDs[imageID] = struct{}{}
		}
	}
	deletedImageIDs := make(map[string]struct{}, len(imageIDs))
	for _, image := range imageIDs {
		if _, ok := excludeImageIDs[image.id]; ok {
			continue
		}
		if _, ok := deletedImageIDs[image.id]; ok {
			continue
		}
		deletedImageIDs[image.id] = struct{}{}
		imgStr := delImageStr + image.name
		t.Log(imgStr)
		if err := client.DeleteImage(image.id); err != nil {
			t.LogFailedWithErr(imgStr, err)
			continue
		}
		t.LogSuccess(imgStr)
	}
	return nil
}

func ensureAppMysqlDBUser(database model.Database, dbConfig dto.AppDatabase) error {
	const host = "%"
	mysqlService := NewIMysqlService()
	users, err := mysqlService.ListUsers(dto.MysqlUserSearch{Database: database.Name})
	if err != nil {
		return err
	}
	userExists := false
	passwordValid := false
	for _, user := range users {
		if user.Username != dbConfig.DbUser || user.Host != host || user.IsDelete {
			continue
		}
		userExists = true
		passwordValid = user.Password == dbConfig.Password
		break
	}
	if !userExists || !passwordValid {
		return buserr.New("ErrDbUserNotValid")
	}

	grants, err := mysqlService.ListGrants(dto.MysqlUserSearch{Database: database.Name})
	if err != nil {
		return err
	}
	for _, grant := range grants {
		if grant.Database == dbConfig.DbName && grant.Username == dbConfig.DbUser && grant.Host == host {
			return nil
		}
	}
	return mysqlService.GrantUser(dto.MysqlGrantCreate{
		Database: database.Name,
		DB:       dbConfig.DbName,
		Username: dbConfig.DbUser,
		Host:     host,
	})
}

func ensureAppPostgresqlDBUser(database model.Database, dbConfig dto.AppDatabase) error {
	pgService := NewIPostgresqlService()
	users, err := pgService.ListUsers(dto.PostgresqlUserSearch{Database: database.Name})
	if err != nil {
		return err
	}
	for _, user := range users {
		if user.Username != dbConfig.DbUser {
			continue
		}
		if user.Password == "" || user.Password != dbConfig.Password {
			return buserr.New("ErrDbUserNotValid")
		}
		if user.SuperUser {
			return nil
		}
		for _, name := range user.Databases {
			if name == dbConfig.DbName {
				return nil
			}
		}
		return pgService.GrantUser(dto.PostgresqlUserGrant{Database: database.Name, Name: dbConfig.DbName, Username: dbConfig.DbUser})
	}
	return buserr.New("ErrDbUserNotValid")
}

func deleteLink(del dto.DelAppLink) error {
	install := del.Install
	resources, _ := appInstallResourceRepo.GetBy(appInstallResourceRepo.WithAppInstallId(install.ID))
	if len(resources) == 0 {
		return nil
	}
	for _, re := range resources {
		switch re.Key {
		case constant.AppMysql, constant.AppMariaDB:
			database, _ := mysqlRepo.Get(repo.WithByID(re.ResourceId))
			if reflect.DeepEqual(database, model.DatabaseMysql{}) {
				continue
			}
			if err := deleteMysqlDatabaseForResourceOwner(del.Ctx, dto.MysqlDBDelete{
				ID:           database.ID,
				ForceDelete:  del.ForceDelete,
				DeleteBackup: true,
				Type:         re.Key,
				Database:     database.MysqlName,
			}, dto.DBResource{Type: constant.TypeApp, Name: install.Name}); err != nil {
				if isMysqlDatabaseResourceInUseError(err) || !del.ForceDelete {
					return err
				}
			}
		case constant.AppPostgresql, constant.AppPgvector:
			pgsqlService := NewIPostgresqlService()
			database, _ := postgresqlRepo.Get(repo.WithByID(re.ResourceId))
			if reflect.DeepEqual(database, model.DatabasePostgresql{}) {
				continue
			}
			if err := pgsqlService.Delete(del.Ctx, dto.PostgresqlDBDelete{
				ID:           database.ID,
				ForceDelete:  del.ForceDelete,
				DeleteBackup: true,
				Type:         re.Key,
				Database:     database.PostgresqlName,
			}); err != nil {
				return err
			}
		}
	}
	return appInstallResourceRepo.DeleteBy(del.Ctx, appInstallResourceRepo.WithAppInstallId(install.ID))
}

func handleUpgradeCompose(install model.AppInstall, detail model.AppDetail, params map[string]interface{}) (map[string]interface{}, error) {
	composeMap := make(map[string]interface{})
	if err := yaml.Unmarshal([]byte(detail.DockerCompose), &composeMap); err != nil {
		return nil, err
	}
	value, ok := composeMap["services"]
	if !ok || value == nil {
		return nil, buserr.New("ErrFileParse")
	}
	servicesMap, ok := value.(map[string]interface{})
	if !ok {
		return nil, buserr.New("ErrFileParse")
	}
	if len(servicesMap) == 1 {
		index := 0
		oldServiceName := ""
		for k := range servicesMap {
			oldServiceName = k
			index++
			if index > 0 {
				break
			}
		}
		servicesMap[install.ServiceName] = servicesMap[oldServiceName]
		if install.ServiceName != oldServiceName {
			delete(servicesMap, oldServiceName)
		}
	}
	serviceValue, ok := servicesMap[install.ServiceName].(map[string]interface{})
	if !ok {
		return nil, buserr.New("ErrFileParse")
	}

	oldComposeMap := make(map[string]interface{})
	if err := yaml.Unmarshal([]byte(install.DockerCompose), &oldComposeMap); err != nil {
		return nil, err
	}
	oldValue, ok := oldComposeMap["services"]
	if !ok || oldValue == nil {
		return nil, buserr.New("ErrFileParse")
	}
	oldValueMap, ok := oldValue.(map[string]interface{})
	if !ok {
		return nil, buserr.New("ErrFileParse")
	}
	oldServiceValueInterface, ok := oldValueMap[install.ServiceName]
	if !ok || oldServiceValueInterface == nil {
		return nil, buserr.New("ErrFileParse")
	}
	oldServiceValue, ok := oldServiceValueInterface.(map[string]interface{})
	if !ok {
		return nil, buserr.New("ErrFileParse")
	}
	if err := inheritAppWeights(install, serviceValue, oldServiceValue); err != nil {
		return nil, err
	}
	if oldServiceValue["restart"] != nil {
		serviceValue["restart"] = oldServiceValue["restart"]
	}
	if install.App.Key == vllmAppKeyForUpgrade {
		if err := applyVllmUpgradeSettings(serviceValue, oldServiceValue, detail.Version, params); err != nil {
			return nil, err
		}
		if vllmTools.IsGB10Version(detail.Version) {
			if err := applyAppWeights(serviceValue, getAppCommonConfig(params), params); err != nil {
				return nil, err
			}
		}
		return composeMap, nil
	}
	if oldServiceValue["deploy"] != nil {
		serviceValue["deploy"] = oldServiceValue["deploy"]
	}
	if install.App.Key == constant.AppOpenresty {
		mergeOpenrestyModuleVolumes(serviceValue, oldServiceValue)
	}
	servicesMap[install.ServiceName] = serviceValue
	composeMap["services"] = servicesMap
	return composeMap, nil
}

// mergeOpenrestyModuleVolumes carries the dynamic module mounts of the old
// compose over to the upgraded one when it does not declare them, so built
// module artifacts and their load configuration stay mounted across upgrades.
func mergeOpenrestyModuleVolumes(serviceValue, oldServiceValue map[string]interface{}) {
	oldVolumes, ok := oldServiceValue["volumes"].([]interface{})
	if !ok {
		return
	}
	newVolumes, _ := serviceValue["volumes"].([]interface{})
	existing := make(map[string]struct{}, len(newVolumes))
	for _, volume := range newVolumes {
		if containerPath, ok := composeVolumeContainerPath(volume); ok {
			existing[containerPath] = struct{}{}
		}
	}
	for _, volume := range oldVolumes {
		containerPath, ok := composeVolumeContainerPath(volume)
		if !ok {
			continue
		}
		if !strings.Contains(containerPath, nginxModuleEnabledConfDir) && !strings.Contains(containerPath, "nginx/modules/1panel") {
			continue
		}
		if _, ok = existing[containerPath]; ok {
			continue
		}
		newVolumes = append(newVolumes, volume)
		existing[containerPath] = struct{}{}
	}
	serviceValue["volumes"] = newVolumes
}

func composeVolumeContainerPath(volume interface{}) (string, bool) {
	volumeStr, ok := volume.(string)
	if !ok {
		return "", false
	}
	parts := strings.Split(volumeStr, ":")
	if len(parts) < 2 {
		return "", false
	}
	return parts[1], true
}

func getUpgradeCompose(install *model.AppInstall, detail model.AppDetail) (string, error) {
	if detail.DockerCompose == "" {
		return "", nil
	}
	if err := validateAppDetailCompose([]byte(install.DockerCompose)); err != nil {
		return "", err
	}
	if err := repairLegacyComposePrimary(install); err != nil {
		return "", err
	}
	envs, err := parseAppInstallEnv(install.Env)
	if err != nil {
		return "", err
	}
	composeMap, err := handleUpgradeCompose(*install, detail, envs)
	if err != nil {
		return "", err
	}
	if install.App.Key == vllmAppKeyForUpgrade && vllmTools.IsGB10Version(detail.Version) {
		content, err := yaml.Marshal(composeMap)
		return string(content), err
	}
	config := getAppCommonConfig(envs)
	if config.ContainerName == "" {
		config.ContainerName = install.ContainerName
		envs[constant.ContainerName] = install.ContainerName
	}
	config.Advanced = true
	if err := AddDockerComposeCommonParam(composeMap, install.ServiceName, config, envs, install.App.Key); err != nil {
		return "", err
	}
	composeByte, err := yaml.Marshal(composeMap)
	if err != nil {
		return "", err
	}
	return string(composeByte), nil
}

func buildNginx(parentTask *task.Task, nginxInstall model.AppInstall, catalogPath string) error {
	fileOp := files.NewFileOp()
	buildPath := path.Join(nginxInstall.GetPath(), nginxModuleBuildDir)
	if !fileOp.Stat(buildPath) {
		return buserr.New("ErrBuildDirNotFound")
	}
	modules, err := loadNginxModulesWithCatalog(nginxInstall, catalogPath)
	if err != nil {
		return err
	}
	previousModules := cloneNginxModules(modules)
	staticBuild := hasEnabledStaticNginxModules(modules)
	if err = configureStaticNginxModules(nginxInstall, modules, ""); err != nil {
		return err
	}
	if staticBuild {
		logStr := fmt.Sprintf("%s %s", i18n.GetMsgByKey("TaskBuild"), i18n.GetMsgByKey("Image"))
		parentTask.LogStart(logStr)
		cmdMgr := cmd.NewCommandMgr(cmd.WithTask(*parentTask), cmd.WithTimeout(120*time.Minute))
		if err = cmdMgr.Run("docker", "compose", "-f", nginxInstall.GetComposePath(), "build"); err != nil {
			return err
		}
		parentTask.LogSuccess(logStr)
	}
	modules, err = buildDynamicNginxModules(nginxInstall, modules, nil, false, "", catalogPath, parentTask)
	if err != nil {
		return err
	}
	return commitNginxModuleBuilds(nginxInstall, previousModules, modules, false, catalogPath)
}

func skipCheckStatus(service types.ServiceConfig) bool {
	for key := range service.Labels {
		if key == "skipStatusCheck" {
			return true
		}
	}
	return false
}

func getContainerNames(install model.AppInstall) ([]string, error) {
	envStr, err := coverEnvJsonToStr(install.Env)
	if err != nil {
		return nil, err
	}
	project, err := docker.GetComposeProject(install.Name, install.GetPath(), []byte(install.DockerCompose), []byte(envStr), true)
	if err != nil {
		return nil, err
	}
	containerMap := make(map[string]struct{})
	for _, service := range project.AllServices() {
		if service.ContainerName == "${CONTAINER_NAME}" || service.ContainerName == "" || skipCheckStatus(service) {
			continue
		}
		containerMap[service.ContainerName] = struct{}{}
	}
	var containerNames []string
	for k := range containerMap {
		containerNames = append(containerNames, k)
	}
	if len(containerNames) == 0 {
		containerNames = append(containerNames, install.ContainerName)
	}
	return containerNames, nil
}

func coverEnvJsonToStr(envJson string) (string, error) {
	envMap := make(map[string]interface{})
	_ = json.Unmarshal([]byte(envJson), &envMap)
	newEnvMap := make(map[string]string, len(envMap))
	MergeAppEnvironment(envMap, newEnvMap)
	envStr, err := gotenv.Marshal(newEnvMap)
	if err != nil {
		return "", err
	}
	return envStr, nil
}

func checkLimit(app model.App) error {
	if app.Limit > 0 {
		installs, err := appInstallRepo.ListBy(context.Background(), appInstallRepo.WithAppId(app.ID))
		if err != nil {
			return err
		}
		if len(installs) >= app.Limit {
			return buserr.New("ErrAppLimit")
		}
	}
	return nil
}

func checkRequiredAndLimit(app model.App) error {
	if err := checkLimit(app); err != nil {
		return err
	}
	return nil
}

func MergeAppEnvironment(params map[string]interface{}, envParams map[string]string) {
	for k, v := range params {
		switch t := v.(type) {
		case string:
			envParams[k] = t
		case float64:
			envParams[k] = strconv.FormatFloat(t, 'f', -1, 32)
		case uint:
			envParams[k] = strconv.Itoa(int(t))
		case int:
			envParams[k] = strconv.Itoa(t)
		case []interface{}:
			strArray := make([]string, len(t))
			for i := range t {
				strArray[i] = strings.ToLower(fmt.Sprintf("%v", t[i]))
			}
			envParams[k] = strings.Join(strArray, ",")
		case map[string]interface{}:
			MergeAppEnvironment(t, envParams)
		}
	}
}

func appDownloadURL(rawURL, version string) (string, error) {
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	query := parsedURL.Query()
	query.Set("v", version)
	parsedURL.RawQuery = query.Encode()
	return parsedURL.String(), nil
}

func currentAppDownloadURL(rawURL string) (string, error) {
	storeVersion, err := settingRepo.GetValueByKey("AppStoreLastModified")
	if err != nil {
		return "", err
	}
	return appDownloadURL(rawURL, storeVersion)
}

func downloadApp(app model.App, appDetail model.AppDetail, appInstall *model.AppInstall, logger *logrus.Logger) (err error) {
	if app.IsLocalApp() || app.IsCustomApp() {
		return nil
	}
	defer func() {
		if err != nil && appInstall != nil {
			appInstall.Status = constant.StatusDownloadErr
			appInstall.Message = err.Error()
		}
	}()
	appResourceDir := path.Join(global.Dir.AppResourceDir, app.Resource)
	appDownloadDir := app.GetAppResourcePath()
	appVersionDir := path.Join(appDownloadDir, appDetail.Version)
	fileOp := files.NewFileOp()
	storeVersion, err := settingRepo.GetValueByKey("AppStoreLastModified")
	if err != nil {
		return err
	}
	cacheVersionPath := path.Join(appVersionDir, ".1panel-appstore-version")
	if !appDetail.Update && fileOp.Stat(appVersionDir) {
		if cachedVersion, readErr := os.ReadFile(cacheVersionPath); readErr == nil && string(cachedVersion) == storeVersion {
			return nil
		}
	}
	downloadURL, err := appDownloadURL(appDetail.DownloadUrl, storeVersion)
	if err != nil {
		return err
	}
	if !fileOp.Stat(appDownloadDir) {
		_ = fileOp.CreateDir(appDownloadDir, constant.DirPerm)
	}
	if !fileOp.Stat(appVersionDir) {
		_ = fileOp.CreateDir(appVersionDir, constant.DirPerm)
	}
	if logger == nil {
		global.LOG.Infof("download app [%s] from %s", app.Name, downloadURL)
	} else {
		logger.Printf("download app [%s] from %s", app.Name, downloadURL)
	}

	filePath := path.Join(appVersionDir, app.Key+"-"+appDetail.Version+".tar.gz")

	if err = files.DownloadFileWithProxy(downloadURL, filePath, req_helper.WithAppStoreUserAgent); err != nil {
		if logger == nil {
			global.LOG.Errorf("download app [%s] error %v", app.Name, err)
		} else {
			logger.Printf("download app [%s] error %v", app.Name, err)
		}
		return
	}
	if err = fileOp.Decompress(context.Background(), filePath, appResourceDir, files.SdkTarGz, ""); err != nil {
		if logger == nil {
			global.LOG.Errorf("decompress app[%s] error %v", app.Name, err)
		} else {
			logger.Printf("decompress app[%s] error %v", app.Name, err)
		}
		return
	}
	_ = fileOp.DeleteFile(filePath)
	if err = os.WriteFile(cacheVersionPath, []byte(storeVersion), constant.FilePerm); err != nil {
		return err
	}
	marked, err := appDetailRepo.MarkDownloaded(appDetail)
	if err != nil {
		return err
	}
	if !marked {
		return buserr.WithDetail("ErrGetCompose", "application resources changed; retry the operation", nil)
	}
	return
}

func copyData(task *task.Task, app model.App, appDetail model.AppDetail, appInstall *model.AppInstall, req request.AppInstallCreate) (err error) {
	fileOp := files.NewFileOp()
	appResourceDir := path.Join(global.Dir.AppResourceDir, app.Resource)

	if app.Resource == constant.AppResourceRemote {
		err = downloadApp(app, appDetail, appInstall, task.Logger)
		if err != nil {
			return
		}
		go func() {
			RequestDownloadCallBack(appDetail.DownloadCallBackUrl)
		}()
	}
	appKey := app.Key
	installAppDir := path.Join(global.Dir.AppInstallDir, app.Key)
	if app.Resource == constant.AppResourceLocal {
		appResourceDir = global.Dir.LocalAppResourceDir
		appKey = strings.TrimPrefix(app.Key, "local")
		installAppDir = path.Join(global.Dir.LocalAppInstallDir, appKey)
	}
	if app.Resource == constant.AppResourceCustom {
		appResourceDir = path.Join(global.Dir.AppResourceDir, "custom")
	}
	resourceDir := path.Join(appResourceDir, appKey, appDetail.Version)

	if !fileOp.Stat(installAppDir) {
		if err = fileOp.CreateDir(installAppDir, constant.DirPerm); err != nil {
			return
		}
	}
	appDir := path.Join(installAppDir, req.Name)
	if fileOp.Stat(appDir) {
		if err = fileOp.DeleteDir(appDir); err != nil {
			return
		}
	}
	if err = fileOp.Copy(resourceDir, installAppDir); err != nil {
		return
	}
	versionDir := path.Join(installAppDir, appDetail.Version)
	if err = fileOp.Rename(versionDir, appDir); err != nil {
		return
	}
	envPath := path.Join(appDir, ".env")
	envParams := make(map[string]string)
	if fileOp.Stat(envPath) {
		envs, _ := gotenv.Read(envPath)
		if envParams = maps.Clone(envs); envParams == nil {
			envParams = make(map[string]string)
		}
	}
	MergeAppEnvironment(req.Params, envParams)
	if err = env.Write(envParams, envPath); err != nil {
		return
	}
	if err := fileOp.WriteFile(appInstall.GetComposePath(), strings.NewReader(appInstall.DockerCompose), constant.DirPerm); err != nil {
		return err
	}
	return
}

func runScript(task *task.Task, appInstall *model.AppInstall, operate string) error {
	workDir := appInstall.GetPath()
	scriptPath := ""
	switch operate {
	case "init":
		scriptPath = path.Join(workDir, "scripts", "init.sh")
	case "upgrade":
		scriptPath = path.Join(workDir, "scripts", "upgrade.sh")
	case "uninstall":
		scriptPath = path.Join(workDir, "scripts", "uninstall.sh")
	case "start":
		scriptPath = path.Join(workDir, "scripts", "start.sh")
	case "stop":
		scriptPath = path.Join(workDir, "scripts", "stop.sh")
	case "restart":
		scriptPath = path.Join(workDir, "scripts", "restart.sh")
	}
	fileOp := files.NewFileOp()
	if !fileOp.Stat(scriptPath) {
		return nil
	}
	_ = fileOp.ChmodR(scriptPath, constant.DirPerm, false)
	logStr := i18n.GetWithName("ExecShell", operate)
	task.LogStart(logStr)

	timeout := 10 * time.Minute
	if operate == "start" || operate == "restart" {
		timeout = time.Hour
		if appInstall.App.Key == "vllm" && vllmTools.IsGB10Version(appInstall.Version) {
			timeout = 2 * time.Hour
		}
	}
	cmdMgr := cmd.NewCommandMgr(cmd.WithTimeout(timeout), cmd.WithWorkDir(workDir), cmd.WithTask(*task))
	if err := cmdMgr.Run("bash", scriptPath); err != nil {
		task.LogFailedWithErr(logStr, err)
		return err
	}
	task.LogSuccess(logStr)
	return nil
}

func checkContainerNameIsExist(containerName, appDir string) (bool, error) {
	client, err := docker.NewDockerClient()
	if err != nil {
		return false, err
	}
	defer client.Close()
	var options container.ListOptions
	list, err := client.ContainerList(context.Background(), options)
	if err != nil {
		return false, err
	}
	for _, container := range list {
		if containerName == container.Names[0][1:] {
			if workDir, ok := container.Labels[composeWorkdirLabel]; ok {
				if workDir != appDir {
					return true, nil
				}
			} else {
				return true, nil
			}
		}

	}
	return false, nil
}

func upApp(task *task.Task, appInstall *model.AppInstall, pullImages, useLifecycleScripts, waitForCluster bool, beforeStart func(*model.AppInstall, *task.Task) error) error {
	logStr := fmt.Sprintf("%s %s", i18n.GetMsgByKey("Run"), i18n.GetMsgByKey("App"))
	if constant.IsClusterApp(appInstall.App.Key) {
		logStr = appInstanceTaskName(*appInstall, "Run")
	}
	upProject := func(appInstall *model.AppInstall) (err error) {
		var (
			out    string
			errMsg string
		)
		if useLifecycleScripts {
			return runScript(task, appInstall, "start")
		}
		if constant.IsClusterApp(appInstall.App.Key) {
			if err := compose.PullComposeImages(appInstall.GetComposePath(), pullImages, task); err != nil {
				return err
			}
		} else if pullImages && appInstall.App.Type != "php" {
			envByte, err := files.NewFileOp().GetContent(appInstall.GetEnvPath())
			if err != nil {
				return err
			}
			images, err := docker.GetImagesFromDockerCompose(envByte, []byte(appInstall.DockerCompose))
			if err != nil {
				return err
			}
			imagePrefix := xpack.MultiNodeProvider.GetImagePrefix()
			dockerCLi, err := docker.NewClient()
			if err != nil {
				return err
			}
			defer dockerCLi.Close()
			for _, image := range images {
				if imagePrefix != "" {
					lastSlashIndex := strings.LastIndex(image, "/")
					if lastSlashIndex != -1 {
						image = image[lastSlashIndex+1:]
					}
					image = imagePrefix + "/" + image
				}

				task.Log(i18n.GetWithName("PullImageStart", image))
				if err = dockerCLi.PullImageWithProcess(task, image); err != nil {
					errOur := err.Error()
					if errOur != "" {
						if strings.Contains(errOur, "no such host") {
							errMsg = i18n.GetMsgByKey("ErrNoSuchHost") + ":"
						}
						if strings.Contains(errOur, "Error response from daemon") {
							errMsg = i18n.GetMsgByKey("PullImageTimeout") + ":"
						}
					}
					appInstall.Message = errMsg + errOur
					installErr := errors.New(appInstall.Message)
					task.LogFailedWithErr(i18n.GetMsgByKey("PullImage"), installErr)
					if exist, _ := dockerCLi.ImageExists(image); !exist {
						return installErr
					} else {
						task.Log(i18n.GetMsgByKey("UseExistImage"))
					}
				} else {
					task.Log(i18n.GetMsgByKey("PullImageSuccess"))
				}
			}
		}
		if beforeStart != nil {
			if err := beforeStart(appInstall, task); err != nil {
				return err
			}
		}
		task.Log(logStr)
		out, err = compose.Up(appInstall.GetComposePath())
		if err != nil {
			if out != "" {
				appInstall.Message = errMsg + out
				err = errors.New(out)
			}
			task.LogFailedWithErr(logStr, err)
			return err
		}
		return
	}
	if containerNames, err := getContainerNames(*appInstall); err == nil && len(containerNames) > 0 {
		appInstall.ContainerName = strings.Join(containerNames, ",")
		_ = appInstallRepo.BatchUpdateBy(map[string]interface{}{"container_name": appInstall.ContainerName}, repo.WithByID(appInstall.ID))
	}
	err := upProject(appInstall)
	if err == nil && waitForCluster {
		err = waitClusterInstallReady(task, *appInstall)
	}
	if err != nil {
		if appInstall.Message == "" {
			appInstall.Message = err.Error()
		}
		appInstall.Status = constant.StatusUpErr
		_ = appInstallRepo.UpdateStatus(appInstall, false)
		return err
	}
	if !useLifecycleScripts {
		task.LogSuccess(logStr)
	}
	if appInstall.RestorePending {
		return nil
	}
	appInstall.Status = constant.StatusRunning
	_ = appInstallRepo.UpdateStatus(appInstall, false)
	return nil
}

func rebuildApp(appInstall model.AppInstall, taskID string, onFailure func(error), releaseClusterOperation func()) error {
	appInstall.Status = constant.StatusRebuilding
	if err := appInstallRepo.Save(context.Background(), &appInstall); err != nil {
		return err
	}
	buildTask, err := newAppInstanceTask(appInstall, task.TaskBuild, taskID)
	if err != nil {
		return handleErr(appInstall, err, "")
	}
	buildTask.AddSubTaskWithOps(buildTask.Name, func(t *task.Task) error {
		if err := resetLocalModelAccountVerification(appInstall); err != nil {
			return err
		}
		var composeOutput string
		runCompose := func(action string, command func(string, ...string) (string, error)) error {
			if releaseClusterOperation != nil {
				return compose.LifecycleWithTask(appInstall.GetComposePath(), action, t, clusterInstallDiagnosticRedactor(appInstall.Env, nil))
			}
			out, err := command(appInstall.GetComposePath())
			composeOutput = out
			if strings.TrimSpace(out) != "" {
				t.Log(out)
			}
			if err != nil {
				return handleErr(appInstall, err, out)
			}
			return nil
		}
		t.Log(appInstanceTaskName(appInstall, "Stop"))
		if err := runCompose("down", compose.Down); err != nil {
			return err
		}
		t.Log(appInstanceTaskName(appInstall, "Run"))
		if err := runCompose("up", compose.Up); err != nil {
			return err
		}
		containerNames, err := getContainerNames(appInstall)
		if err != nil {
			if releaseClusterOperation != nil {
				return err
			}
			return handleErr(appInstall, err, composeOutput)
		}
		appInstall.ContainerName = strings.Join(containerNames, ",")
		if releaseClusterOperation != nil {
			return completeTrackedClusterStartup(t, &appInstall)
		}
		appInstall.Status = constant.StatusRunning
		return appInstallRepo.Save(context.Background(), &appInstall)
	}, nil, 0, 0)
	finish := func(err error) {
		if err == nil {
			return
		}
		if onFailure != nil {
			onFailure(err)
		} else {
			_ = handleErr(appInstall, err, "")
		}
	}
	if releaseClusterOperation != nil {
		if err := buildTask.ExecuteAsync(func(err error) {
			defer releaseClusterOperation()
			if err != nil {
				persistTrackedClusterFailure(&appInstall, taskID, err)
			}
		}); err != nil {
			return handleErr(appInstall, err, "")
		}
		return nil
	}
	go func() { finish(buildTask.Execute()) }()
	return nil
}

func getAppDetails(details []model.AppDetail, versions []dto.AppConfigVersion) map[string]model.AppDetail {
	appDetails := make(map[string]model.AppDetail, len(details))
	for _, old := range details {
		old.Status = constant.AppTakeDown
		appDetails[old.Version] = old
	}
	for _, v := range versions {
		version := v.Name
		detail, ok := appDetails[version]
		if ok {
			detail.Status = constant.AppNormal
			appDetails[version] = detail
		} else {
			appDetails[version] = model.AppDetail{
				Version: version,
				Status:  constant.AppNormal,
			}
		}
	}
	return appDetails
}

func getApps(oldApps []model.App, items []dto.AppDefine, systemVersion string, task *task.Task) map[string]model.App {
	apps := make(map[string]model.App, len(oldApps))
	for _, old := range oldApps {
		old.Status = constant.AppTakeDown
		apps[old.Key] = old
	}
	for _, item := range items {
		config := item.AppProperty
		if config.Version > 0 && common.CompareVersion(strconv.FormatFloat(config.Version, 'f', -1, 64), systemVersion) {
			task.Log(i18n.GetWithName("AppVersionNotMatch", item.Name))
			continue
		}
		if config.Deprecated > 0 && common.CompareAppVersion(systemVersion, strconv.FormatFloat(config.Deprecated, 'f', -1, 64)) {
			continue
		}

		key := config.Key
		app, ok := apps[key]
		if !ok {
			app = model.App{}
		}
		app.RequiredPanelVersion = config.Version
		app.Resource = constant.AppResourceRemote
		app.Name = item.Name
		app.Limit = config.Limit
		app.Key = key
		app.ShortDescZh = config.ShortDescZh
		app.ShortDescEn = config.ShortDescEn
		description, _ := json.Marshal(config.Description)
		app.Description = string(description)
		app.Website = config.Website
		app.Document = config.Document
		app.Github = config.Github
		app.Type = config.Type
		app.CrossVersionUpdate = config.CrossVersionUpdate
		app.Status = constant.AppNormal
		app.LastModified = item.LastModified
		app.ReadMe = item.ReadMe
		app.MemoryRequired = config.MemoryRequired
		app.Architectures = strings.Join(config.Architectures, ",")
		app.GpuSupport = config.GpuSupport
		app.BatchInstallSupport = config.BatchInstallSupport
		if appicon.IsRemoteURL(item.Icon) {
			app.Icon = item.Icon
		} else if item.Icon != "" {
			global.LOG.Warnf("[AppStore] invalid icon URL for app %s, keeping existing icon", key)
		}
		apps[key] = app
	}
	return apps
}

func handleLocalAppDetail(versionDir string, appDetail *model.AppDetail) error {
	fileOp := files.NewFileOp()
	dockerComposePath := path.Join(versionDir, "docker-compose.yml")
	if !fileOp.Stat(dockerComposePath) {
		return buserr.WithName("ErrFileNotFound", "docker-compose.yml")
	}
	dockerComposeByte, _ := fileOp.GetContent(dockerComposePath)
	if dockerComposeByte == nil {
		return buserr.WithName("ErrFileParseApp", "docker-compose.yml")
	}
	appDetail.DockerCompose = string(dockerComposeByte)
	paramPath := path.Join(versionDir, "data.yml")
	if !fileOp.Stat(paramPath) {
		return buserr.WithName("ErrFileNotFound", "data.yml")
	}
	paramByte, _ := fileOp.GetContent(paramPath)
	if paramByte == nil {
		return buserr.WithName("ErrFileNotFound", "data.yml")
	}
	appParamConfig := dto.LocalAppParam{}
	if err := yaml.Unmarshal(paramByte, &appParamConfig); err != nil {
		return buserr.WithMap("ErrFileParseApp", map[string]interface{}{"name": "data.yml", "err": err.Error()}, err)
	}
	dataJson, err := json.Marshal(appParamConfig.AppParams)
	if err != nil {
		return buserr.WithMap("ErrFileParseApp", map[string]interface{}{"name": "data.yml", "err": err.Error()}, err)
	}
	var appParam dto.AppForm
	if err = json.Unmarshal(dataJson, &appParam); err != nil {
		return buserr.WithMap("ErrFileParseApp", map[string]interface{}{"name": "data.yml", "err": err.Error()}, err)
	}
	for _, formField := range appParam.FormFields {
		if strings.Contains(formField.EnvKey, " ") {
			return buserr.WithName("ErrAppParamKey", formField.EnvKey)
		}
	}

	var dataMap map[string]interface{}
	err = yaml.Unmarshal(paramByte, &dataMap)
	if err != nil {
		return buserr.WithMap("ErrFileParseApp", map[string]interface{}{"name": "data.yml", "err": err.Error()}, err)
	}

	additionalProperties, _ := dataMap["additionalProperties"].(map[string]interface{})
	formFieldsInterface, ok := additionalProperties["formFields"]
	if ok {
		formFields, ok := formFieldsInterface.([]interface{})
		if !ok {
			return buserr.WithName("ErrAppParamKey", "formFields")
		}
		for _, item := range formFields {
			field := item.(map[string]interface{})
			for key, value := range field {
				if value == nil {
					return buserr.WithName("ErrAppParamKey", key)
				}
			}
		}
	}

	appDetail.Params = string(dataJson)
	return nil
}

func handleLocalApp(appDir string) (app *model.App, err error) {
	fileOp := files.NewFileOp()
	configYamlPath := path.Join(appDir, "data.yml")
	if !fileOp.Stat(configYamlPath) {
		err = buserr.WithName("ErrFileNotFound", "data.yml")
		return
	}
	iconPath := path.Join(appDir, "logo.png")
	if !fileOp.Stat(iconPath) {
		err = buserr.WithName("ErrFileNotFound", "logo.png")
		return
	}
	configYamlByte, err := fileOp.GetContent(configYamlPath)
	if err != nil {
		err = buserr.WithMap("ErrFileParseApp", map[string]interface{}{"name": "data.yml", "err": err.Error()}, err)
		return
	}
	localAppDefine := dto.LocalAppAppDefine{}
	if err = yaml.Unmarshal(configYamlByte, &localAppDefine); err != nil {
		err = buserr.WithMap("ErrFileParseApp", map[string]interface{}{"name": "data.yml", "err": err.Error()}, err)
		return
	}
	appDefine := localAppDefine.AppProperty
	app = &model.App{}
	app.Name = appDefine.Name
	app.TagsKey = append(appDefine.Tags, "Local")
	app.Type = appDefine.Type
	app.CrossVersionUpdate = appDefine.CrossVersionUpdate
	app.Limit = appDefine.Limit
	app.Recommend = appDefine.Recommend
	app.Website = appDefine.Website
	app.Github = appDefine.Github
	app.Document = appDefine.Document
	if appDefine.ShortDescZh != "" {
		appDefine.Description.Zh = appDefine.ShortDescZh
	}
	if appDefine.ShortDescEn != "" {
		appDefine.Description.En = appDefine.ShortDescEn
	}
	desc, _ := json.Marshal(appDefine.Description)
	app.Description = string(desc)
	app.Key = "local" + appDefine.Key
	app.Architectures = strings.Join(appDefine.Architectures, ",")
	app.GpuSupport = appDefine.GpuSupport
	app.MemoryRequired = appDefine.MemoryRequired

	app.Resource = constant.AppResourceLocal
	app.Status = constant.AppNormal
	app.Recommend = 9999
	readMeByte, readMeErr := fileOp.GetContent(path.Join(appDir, "README.md"))
	if readMeErr == nil {
		app.ReadMe = string(readMeByte)
	}
	iconByte, _ := fileOp.GetContent(iconPath)
	if iconByte != nil {
		iconStr := base64.StdEncoding.EncodeToString(iconByte)
		app.Icon = iconStr
	}
	return
}

func handleErr(install model.AppInstall, err error, out string) error {
	reErr := err
	install.Message = err.Error()
	if out != "" {
		install.Message = out
		reErr = errors.New(out)
	}
	install.Status = constant.StatusUpErr
	_ = appInstallRepo.Save(context.Background(), &install)
	return reErr
}

func doNotNeedSync(installed model.AppInstall) bool {
	return appInstallOperationPending(installed.Status) || installed.Status == constant.StatusSyncing ||
		installed.Status == constant.StatusInstallErr || installed.Status == constant.StatusUpgradeErr || installed.Status == constant.StatusUpErr
}

func synAppInstall(containers map[string]container.Summary, appInstall *model.AppInstall, force bool) {
	if appInstall.RestorePending {
		return
	}
	oldStatus := appInstall.Status
	oldContainerName := appInstall.ContainerName
	if appInstall.App.Key == "vllm" && !strings.Contains(appInstall.ContainerName, ",") {
		if _, exists := containers["/"+appInstall.ContainerName]; !exists {
			matchedNames := make(map[string]struct{})
			for _, con := range containers {
				if con.Labels["com.docker.compose.project.working_dir"] == appInstall.GetPath() &&
					con.Labels["com.docker.compose.service"] == appInstall.ServiceName &&
					!strings.EqualFold(con.Labels["com.docker.compose.oneoff"], "true") && len(con.Names) > 0 {
					matchedNames[strings.TrimPrefix(con.Names[0], "/")] = struct{}{}
				}
			}
			if len(matchedNames) == 1 {
				for name := range matchedNames {
					appInstall.ContainerName = name
				}
			}
		}
	}
	containerNames := strings.Split(appInstall.ContainerName, ",")
	notFoundNames := make([]string, 0)
	exitNames := make([]string, 0)
	exitedCount := 0
	pausedCount := 0
	runningCount := 0
	restartingCount := 0
	total := len(containerNames)
	for _, name := range containerNames {
		if con, ok := containers["/"+name]; ok {
			switch con.State {
			case "exited":
				exitedCount++
				exitNames = append(exitNames, name)
			case "running":
				runningCount++
			case "restarting":
				restartingCount++
			case "paused":
				pausedCount++
			}
		} else {
			notFoundNames = append(notFoundNames, name)
		}
	}
	switch {
	case exitedCount == total:
		appInstall.Status = constant.StatusStopped
	case runningCount == total:
		appInstall.Status = constant.StatusRunning
		if oldStatus == constant.StatusRunning && oldContainerName == appInstall.ContainerName {
			return
		}
	case restartingCount == total:
		appInstall.Status = constant.StatusRestarting
	case pausedCount == total:
		appInstall.Status = constant.StatusPaused
	case len(notFoundNames) == total:
		if appInstall.App.Key == "vllm" {
			switch oldStatus {
			case constant.StatusInstallErr, constant.StatusUpgradeErr, constant.StatusUpErr:
				return
			}
			appInstall.Status = constant.StatusStopped
			appInstall.Message = ""
		} else {
			if appInstall.Status == constant.StatusUpErr && !force {
				return
			}
			appInstall.Status = constant.StatusError
			appInstall.Message = buserr.WithName("ErrContainerNotFound", strings.Join(notFoundNames, ",")).Error()
		}
	default:
		var msg string
		if exitedCount > 0 {
			msg = buserr.WithName("ErrContainerMsg", strings.Join(exitNames, ",")).Error()
		}
		if len(notFoundNames) > 0 {
			msg += buserr.WithName("ErrContainerNotFound", strings.Join(notFoundNames, ",")).Error()
		}
		if msg == "" {
			msg = buserr.New("ErrAppWarn").Error()
		}
		appInstall.Message = msg
		appInstall.Status = constant.StatusUnHealthy
	}
	_ = appInstallRepo.UpdateStatus(appInstall, true)
}

func handleInstalled(appInstallList []model.AppInstall, updated, sync, checkUpdate bool) ([]response.AppInstallDTO, error) {
	return handleInstalledWithContext(context.Background(), appInstallList, updated, sync, checkUpdate)
}

func handleInstalledWithContext(ctx context.Context, appInstallList []model.AppInstall, updated, sync, checkUpdate bool) ([]response.AppInstallDTO, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var (
		res           []response.AppInstallDTO
		containersMap map[string]container.Summary
	)
	syncContainers := sync
	for _, installed := range appInstallList {
		if installed.App.Key == "ollama" || installed.App.Key == "vllm" {
			syncContainers = true
			break
		}
	}
	if syncContainers {
		cli, err := docker.NewClientWithContext(ctx)
		if err != nil {
			return nil, err
		}
		defer cli.Close()
		containers, err := cli.ListAllContainersWithContext(ctx)
		if err != nil {
			return nil, err
		}
		containersMap = make(map[string]container.Summary, len(containers))
		for _, contain := range containers {
			containersMap[contain.Names[0]] = contain
		}
	}

	for _, installed := range appInstallList {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		localEngine := installed.App.Key == "ollama" || installed.App.Key == "vllm"
		if localEngine {
			operationTask, err := taskRepo.GetExecutingTask(task.TaskScopeApp, installed.ID)
			if err != nil {
				return nil, err
			}
			installed.TaskID = operationTask.ID
			if operationTask.ID != "" {
				installed.Status = localEngineTaskStatus(operationTask.Operate, installed.Status)
			} else {
				synAppInstall(containersMap, &installed, true)
			}
		} else if sync && appInstallOperationPending(installed.Status) {
			if err := syncAppInstallStatus(&installed, false); err != nil {
				return nil, err
			}
		}
		if updated && ignoreUpdate(installed) {
			continue
		}

		if sync && !localEngine && !doNotNeedSync(installed) {
			synAppInstall(containersMap, &installed, false)
		}

		resourceKeys := getAppInstallResourceKeys(installed.ID)
		envMap := make(map[string]interface{})
		_ = json.Unmarshal([]byte(installed.Env), &envMap)
		installDTO := response.AppInstallDTO{
			ID:          installed.ID,
			Name:        installed.Name,
			AppID:       installed.AppId,
			AppDetailID: installed.AppDetailId,
			Version:     installed.Version,
			Status:      installed.Status,
			TaskID:      installed.TaskID,
			Message:     installed.Message,
			HttpPort:    installed.HttpPort,
			HttpsPort:   installed.HttpsPort,
			AppName:     installed.App.Name,
			Icon:        appicon.RemoteURL(installed.App.Icon),
			AppKey:      installed.App.Key,
			AppType:     installed.App.Type,
			Path:        installed.GetPath(),
			CreatedAt:   installed.CreatedAt,
			WebUI:       installed.WebUI,
			App: response.AppDetail{
				Github:   installed.App.Github,
				Website:  installed.App.Website,
				Document: installed.App.Document,
			},
			Favorite:     installed.Favorite,
			SortOrder:    installed.SortOrder,
			Container:    installed.ContainerName,
			ServiceName:  strings.ToLower(installed.ServiceName),
			ResourceKeys: resourceKeys,
			Env:          envMap,
		}

		if !updated && !checkUpdate {
			installDTO.LinkDB = hasLinkDBFromKeys(resourceKeys)
			res = append(res, installDTO)
			continue
		}

		var checked bool
		if supportsAppUpdates(installed) {
			installDTO.DockerCompose = installed.DockerCompose
			installDTO.IsEdit = isEditCompose(installed)
			var err error
			installDTO.CanUpdate, checked, err = checkAppUpgrade(installed)
			if err != nil {
				return nil, err
			}
		}
		if !checked {
			if checkUpdate {
				installDTO.LinkDB = hasLinkDBFromKeys(resourceKeys)
				res = append(res, installDTO)
			}
			continue
		}

		if updated && !installDTO.CanUpdate {
			continue
		}
		installDTO.LinkDB = !updated && hasLinkDBFromKeys(resourceKeys)
		res = append(res, installDTO)
	}

	return res, nil
}

func supportsAppUpdates(installed model.AppInstall) bool {
	return installed.Version != "latest" && !isPanelMCPApp(installed.App)
}

// The installed-app view distinguishes a missing comparison version from a completed check.
func checkAppUpgrade(installed model.AppInstall) (available, checked bool, err error) {
	if installed.App.Key == vllmAppKeyForUpgrade {
		versions, err := getAppUpdateVersions(installed.App, installed, request.AppUpdateVersion{LoadCompose: new(false)})
		return len(versions) > 0, true, err
	}

	details, err := appDetailRepo.GetBy(appDetailRepo.WithAppId(installed.App.ID), repo.WithAvailableAppStatus())
	if err != nil {
		return false, false, err
	}

	var versions []string
	for _, appDetail := range details {
		if !isAIGatewayUpgradeVersionAllowed(installed.App.Key, installed.Version, appDetail.Version) {
			continue
		}
		ignores, _ := appIgnoreUpgradeRepo.List(runtimeRepo.WithDetailId(appDetail.ID), appIgnoreUpgradeRepo.WithScope("version"))
		if len(ignores) > 0 {
			continue
		}
		if isCrossAppVersion(installed.App.Key, installed.Version, appDetail.Version) && !installed.App.CrossVersionUpdate {
			continue
		}
		versions = append(versions, appDetail.Version)
	}
	if len(versions) == 0 {
		return false, false, nil
	}

	versions = sortAppVersions(installed.App.Key, versions)
	lastVersion := versions[0]
	if installed.App.Key == constant.AppMysql || installed.App.Key == constant.AppMysqlCluster {
		majorVersion := getMajorVersion(installed.Version)
		for _, version := range versions {
			if strings.HasPrefix(version, majorVersion) {
				lastVersion = version
				break
			}
		}
	}

	if isCrossAppVersion(installed.App.Key, installed.Version, lastVersion) {
		return installed.App.CrossVersionUpdate, true, nil
	}
	return isNewerAppVersion(installed.App.Key, lastVersion, installed.Version), true, nil
}

func getAppInstallByKey(key string) (model.AppInstall, error) {
	app, err := appRepo.GetFirst(appRepo.WithKey(key))
	if err != nil {
		return model.AppInstall{}, err
	}
	appInstall, err := appInstallRepo.GetFirst(appInstallRepo.WithAppId(app.ID))
	if err != nil {
		return model.AppInstall{}, err
	}
	return appInstall, nil
}

func getAppInstallPort(key string) (httpPort, httpsPort int, err error) {
	install, err := getAppInstallByKey(key)
	if err != nil {
		return
	}
	httpPort = install.HttpPort
	httpsPort = install.HttpsPort
	return
}

func updateToolApp(installed *model.AppInstall) {
	tooKey, ok := dto.AppToolMap[installed.App.Key]
	if !ok {
		return
	}
	toolInstall, _ := getAppInstallByKey(tooKey)
	if reflect.DeepEqual(toolInstall, model.AppInstall{}) {
		return
	}
	paramMap := make(map[string]string)
	_ = json.Unmarshal([]byte(installed.Param), &paramMap)
	envMap := make(map[string]interface{})
	_ = json.Unmarshal([]byte(toolInstall.Env), &envMap)
	if password, ok := paramMap["PANEL_DB_ROOT_PASSWORD"]; ok {
		envMap["PANEL_DB_ROOT_PASSWORD"] = password
	}
	if _, ok := envMap["PANEL_REDIS_HOST"]; ok {
		envMap["PANEL_REDIS_HOST"] = installed.ServiceName
	}
	if _, ok := envMap["PANEL_DB_HOST"]; ok {
		envMap["PANEL_DB_HOST"] = installed.ServiceName
	}

	envPath := path.Join(toolInstall.GetPath(), ".env")
	contentByte, err := json.Marshal(envMap)
	if err != nil {
		global.LOG.Errorf("update tool app [%s] error : %s", toolInstall.Name, err.Error())
		return
	}
	envFileMap := make(map[string]string)
	MergeAppEnvironment(envMap, envFileMap)
	if err = env.Write(envFileMap, envPath); err != nil {
		global.LOG.Errorf("update tool app [%s] error : %s", toolInstall.Name, err.Error())
		return
	}
	toolInstall.Env = string(contentByte)
	if err := appInstallRepo.Save(context.Background(), &toolInstall); err != nil {
		global.LOG.Errorf("update tool app [%s] error : %s", toolInstall.Name, err.Error())
		return
	}
	if out, err := compose.Down(toolInstall.GetComposePath()); err != nil {
		global.LOG.Errorf("update tool app [%s] error : %s", toolInstall.Name, out)
		return
	}
	if out, err := compose.Up(toolInstall.GetComposePath()); err != nil {
		global.LOG.Errorf("update tool app [%s] error : %s", toolInstall.Name, out)
		return
	}
}

func AddDockerComposeCommonParam(composeMap map[string]interface{}, serviceName string, req request.AppContainerConfig, params map[string]interface{}, appKey string) error {
	services, serviceValid := composeMap["services"].(map[string]interface{})
	if !serviceValid {
		return buserr.New("ErrFileParse")
	}
	imagePreFix := xpack.MultiNodeProvider.GetImagePrefix()
	if imagePreFix != "" {
		for name, service := range services {
			serviceValue := service.(map[string]interface{})
			if image, ok := serviceValue["image"]; ok {
				imageStr := image.(string)
				if appKey == vllmAppKeyForUpgrade && name == serviceName && imageStr == "${IMAGE}" {
					continue
				}
				lastSlashIndex := strings.LastIndex(imageStr, "/")
				if lastSlashIndex != -1 {
					imageStr = imageStr[lastSlashIndex+1:]
				}
				imageStr = imagePreFix + "/" + imageStr
				serviceValue["image"] = imageStr
			}
		}
	}

	service, serviceExist := services[serviceName]
	if !serviceExist {
		return buserr.New("ErrFileParse")
	}
	serviceValue := service.(map[string]interface{})
	if appKey == "vllm" {
		if name, _ := serviceValue["container_name"].(string); strings.TrimSpace(name) == "" {
			serviceValue["container_name"] = "${CONTAINER_NAME}"
		}
	}

	deploy := map[string]interface{}{}
	if de, ok := serviceValue["deploy"]; ok {
		deploy = de.(map[string]interface{})
	}
	resource := map[string]interface{}{}
	if res, ok := deploy["resources"]; ok {
		resource = res.(map[string]interface{})
	}
	resource["limits"] = map[string]interface{}{
		"cpus":   "${CPUS}",
		"memory": "${MEMORY_LIMIT}",
	}
	if req.GpuConfig {
		resource["reservations"] = map[string]interface{}{
			"devices": []map[string]interface{}{
				{
					"driver":       "nvidia",
					"count":        "all",
					"capabilities": []string{"gpu"},
				},
			},
		}
	}
	deploy["resources"] = resource
	serviceValue["deploy"] = deploy

	if req.RestartPolicy != "" && !isOneShotComposeService(services, serviceName) {
		if req.RestartPolicy == "on-failure" {
			serviceValue["restart"] = "on-failure:5"
		} else {
			serviceValue["restart"] = req.RestartPolicy
		}
	}

	ports, ok := serviceValue["ports"].([]interface{})
	if ok {
		for i, port := range ports {
			if config, ok := port.(map[string]interface{}); ok {
				config["host_ip"] = "${HOST_IP}"
				if req.Advanced && req.AllowPort && req.SpecifyIP == "" {
					delete(config, "host_ip")
				}
				continue
			}
			portStr := fmt.Sprint(port)
			parts := []string{}
			depth, start := 0, 0
			for index, char := range portStr {
				switch char {
				case '[', '{':
					depth++
				case ']', '}':
					depth--
				case ':':
					if depth == 0 {
						parts = append(parts, portStr[start:index])
						start = index + 1
					}
				}
			}
			parts = append(parts, portStr[start:])
			switch len(parts) {
			case 1:
				parts = []string{"", "", parts[0]}
			case 2:
				parts = append([]string{""}, parts...)
			case 3:
			default:
				return fmt.Errorf("invalid port mapping: %s", portStr)
			}
			parts[0] = "${HOST_IP}"
			if req.Advanced && req.AllowPort && strings.Contains(req.SpecifyIP, ":") {
				parts[0] = "[${HOST_IP}]"
			}
			ports[i] = strings.Join(parts, ":")
		}
		serviceValue["ports"] = ports
	}

	params[constant.CPUS] = "0"
	params[constant.MemoryLimit] = "0"
	if req.Advanced {
		if err := applyAppWeights(serviceValue, req, params); err != nil {
			return err
		}
		if req.CpuQuota > 0 {
			params[constant.CPUS] = req.CpuQuota
		}
		if req.MemoryLimit > 0 {
			params[constant.MemoryLimit] = strconv.FormatFloat(req.MemoryLimit, 'f', -1, 32) + req.MemoryUnit
		}
	}
	_, portExist := serviceValue["ports"].([]interface{})
	if portExist {
		allowHost := "127.0.0.1"
		if req.Advanced && req.AllowPort {
			allowHost = req.SpecifyIP
		}
		params[constant.HostIP] = allowHost
	}
	services[serviceName] = serviceValue
	return nil
}

func parseAppInstallEnv(content string) (map[string]interface{}, error) {
	var envs map[string]interface{}
	if err := json.Unmarshal([]byte(content), &envs); err != nil {
		return nil, buserr.WithNameAndErr("ErrFileParseApp", "app_installs.env", err)
	}
	if envs == nil {
		return nil, buserr.WithDetail("ErrInvalidParams", "app_installs.env", nil)
	}
	for _, key := range []string{constant.HostIP, constant.MemoryLimit, constant.ContainerName} {
		if value, exists := envs[key]; exists {
			if _, ok := value.(string); !ok {
				return nil, buserr.WithDetail("ErrInvalidParams", "app_installs.env."+key, nil)
			}
		}
	}
	return envs, nil
}

func getAppCommonConfig(envs map[string]interface{}) request.AppContainerConfig {
	config := request.AppContainerConfig{
		CPUShares:   appWeight(envs[constant.AppCPUShares], 2, 262144),
		BlkioWeight: appWeight(envs[constant.AppBlkioWeight], 10, 1000),
	}

	if hostIp, ok := envs[constant.HostIP]; ok {
		config.AllowPort = hostIp.(string) != "127.0.0.1"
		config.SpecifyIP = hostIp.(string)
	} else {
		config.AllowPort = true
	}
	if cpuCore, ok := envs[constant.CPUS]; ok {
		numStr, ok := cpuCore.(string)
		if ok {
			num, err := strconv.ParseFloat(numStr, 64)
			if err == nil {
				config.CpuQuota = num
			}
		} else {
			num64, flOk := cpuCore.(float64)
			if flOk {
				config.CpuQuota = num64
			}
		}
	} else {
		config.CpuQuota = 0
	}
	if memLimit, ok := envs[constant.MemoryLimit]; ok {
		matches := re.GetRegex(re.NumberAlphaPattern).FindStringSubmatch(memLimit.(string))
		if len(matches) == 3 {
			num, err := strconv.ParseFloat(matches[1], 64)
			if err == nil {
				unit := matches[2]
				config.MemoryLimit = num
				config.MemoryUnit = unit
			}
		}
	} else {
		config.MemoryLimit = 0
		config.MemoryUnit = "M"
	}

	if containerName, ok := envs[constant.ContainerName]; ok {
		config.ContainerName = containerName.(string)
	}

	return config
}

func isHostModel(dockerCompose string) bool {
	composeMap := make(map[string]interface{})
	_ = yaml.Unmarshal([]byte(dockerCompose), &composeMap)
	services, serviceValid := composeMap["services"].(map[string]interface{})
	if !serviceValid {
		return false
	}
	for _, service := range services {
		serviceValue := service.(map[string]interface{})
		if value, ok := serviceValue["network_mode"]; ok && value == "host" {
			return true
		}
	}
	return false
}

func copyAppDetailMissing(fileOp files.FileOp, srcDir, dstDir string) error {
	return copyAppDetailMissingTracked(fileOp, srcDir, dstDir, nil)
}

func copyAppDetailMissingTracked(fileOp files.FileOp, srcDir, dstDir string, createdPaths *[]string) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		srcPath := path.Join(srcDir, entry.Name())
		dstPath := path.Join(dstDir, entry.Name())
		if !fileOp.Stat(dstPath) {
			if createdPaths != nil {
				*createdPaths = append(*createdPaths, dstPath)
			}
			if entry.IsDir() {
				if err := fileOp.CopyDir(srcPath, dstDir); err != nil {
					return err
				}
				continue
			}
			if err := fileOp.CopyFile(srcPath, dstDir); err != nil {
				return err
			}
			continue
		}
		if !entry.IsDir() {
			continue
		}
		if err := copyAppDetailMissingTracked(fileOp, srcPath, dstPath, createdPaths); err != nil {
			return err
		}
	}
	return nil
}

// Only service selectors carry a panel database name. Text fields carry a literal host.
func resolveRedisParams(params map[string]interface{}, formJSON string, legacy bool) error {
	host, supplied := params["PANEL_REDIS_HOST"]
	name, _ := host.(string)
	if !supplied || formJSON == "" || (legacy && (name == "" || params["PANEL_REDIS_HOST_NAME"] != nil)) {
		return nil
	}
	var form dto.AppForm
	if err := json.Unmarshal([]byte(formJSON), &form); err != nil {
		return err
	}
	for _, field := range form.FormFields {
		if field.EnvKey != "PANEL_REDIS_HOST" || field.Type != "service" {
			continue
		}
		if name == "" && !field.Required {
			return nil
		}
		database, err := databaseRepo.Get(repo.WithByName(name), repo.WithTypes([]string{constant.AppRedis, constant.AppRedisCluster}))
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if legacy {
				return nil
			}
			return buserr.WithName("ErrDatabaseNotFound", name)
		}
		if err != nil {
			return err
		}
		if !legacy && database.AppInstallID > 0 {
			install, err := appInstallRepo.GetFirst(repo.WithByID(database.AppInstallID))
			if err != nil {
				return err
			}
			if install.Status != constant.StatusRunning {
				return buserr.WithName("ErrAppIsDown", install.Name)
			}
		}
		params["PANEL_REDIS_HOST_NAME"] = name
		params["PANEL_REDIS_HOST"] = database.Address
		if port := params["PANEL_REDIS_PORT"]; !legacy || port == nil || port == "" {
			params["PANEL_REDIS_PORT"] = database.Port
		}
		if password, ok := params["PANEL_REDIS_ROOT_PASSWORD"].(string); ok && password == "" {
			params["PANEL_REDIS_ROOT_PASSWORD"] = database.Password
		}
		return nil
	}
	return nil
}

func selectPrimaryComposeService(servicesMap map[string]interface{}, composeContent string, appKey string) string {
	if len(servicesMap) == 0 {
		return ""
	}
	ordered := orderedComposeServices(servicesMap, composeContent)
	if len(ordered) == 1 {
		return ordered[0]
	}

	oneShot := collectOneShotComposeServices(servicesMap)
	candidates := make([]string, 0, len(ordered))
	for _, name := range ordered {
		if _, skip := oneShot[name]; !skip {
			candidates = append(candidates, name)
		}
	}
	if len(candidates) == 0 {
		candidates = ordered
	}

	for _, name := range candidates {
		serviceMap, ok := servicesMap[name].(map[string]interface{})
		if !ok {
			continue
		}
		if containerName, ok := serviceMap["container_name"].(string); ok && strings.TrimSpace(containerName) == "${CONTAINER_NAME}" {
			return name
		}
	}
	if appKey != "" {
		for _, name := range candidates {
			if name == appKey {
				return name
			}
		}
		for _, name := range candidates {
			if strings.EqualFold(name, appKey) {
				return name
			}
		}
	}
	return candidates[0]
}

func orderedComposeServices(services map[string]interface{}, content string) []string {
	var doc struct{ Services yaml.Node }
	var names []string
	seen := make(map[string]bool, len(services))
	if yaml.Unmarshal([]byte(content), &doc) == nil && doc.Services.Kind == yaml.MappingNode {
		for i := 0; i < len(doc.Services.Content); i += 2 {
			name := doc.Services.Content[i].Value
			if _, exists := services[name]; exists && !seen[name] {
				names = append(names, name)
				seen[name] = true
			}
		}
	}
	var remaining []string
	for name := range services {
		if !seen[name] {
			remaining = append(remaining, name)
		}
	}
	sort.Strings(remaining)
	return append(names, remaining...)
}

func collectOneShotComposeServices(servicesMap map[string]interface{}) map[string]struct{} {
	oneShot := make(map[string]struct{})
	for name, rawService := range servicesMap {
		serviceMap, ok := rawService.(map[string]interface{})
		if !ok {
			continue
		}
		if hasSkipStatusCheckLabel(serviceMap) {
			oneShot[name] = struct{}{}
		}
		dependsOn, ok := serviceMap["depends_on"].(map[string]interface{})
		if !ok {
			continue
		}
		for depName, depRaw := range dependsOn {
			depCfg, ok := depRaw.(map[string]interface{})
			if !ok {
				continue
			}
			if cond, ok := depCfg["condition"].(string); ok && strings.TrimSpace(cond) == "service_completed_successfully" {
				oneShot[depName] = struct{}{}
			}
		}
	}
	return oneShot
}

func isOneShotComposeService(servicesMap map[string]interface{}, serviceName string) bool {
	if len(servicesMap) <= 1 {
		return false
	}
	_, ok := collectOneShotComposeServices(servicesMap)[serviceName]
	return ok
}

func hasSkipStatusCheckLabel(serviceMap map[string]interface{}) bool {
	labels, ok := serviceMap["labels"]
	if !ok || labels == nil {
		return false
	}
	switch v := labels.(type) {
	case map[string]interface{}:
		raw, exists := v["skipStatusCheck"]
		if !exists {
			return false
		}
		return !strings.EqualFold(strings.TrimSpace(fmt.Sprint(raw)), "false")
	case []interface{}:
		for _, item := range v {
			str, ok := item.(string)
			if !ok {
				continue
			}
			parts := strings.SplitN(strings.TrimSpace(str), "=", 2)
			if parts[0] == "skipStatusCheck" {
				if len(parts) == 1 {
					return true
				}
				return !strings.EqualFold(strings.TrimSpace(parts[1]), "false")
			}
		}
	}
	return false
}

func installedComposeService(services map[string]interface{}, content, saved, appKey string) string {
	if _, ok := services[saved]; ok && !isOneShotComposeService(services, saved) {
		return saved
	}
	return selectPrimaryComposeService(services, content, appKey)
}

// Older multi-service installations could have recorded the migration job as the main service.
func repairLegacyComposePrimary(install *model.AppInstall) error {
	if install.DockerCompose == "" {
		return nil
	}
	var doc map[string]interface{}
	if err := yaml.Unmarshal([]byte(install.DockerCompose), &doc); err != nil {
		return err
	}
	services, _ := doc["services"].(map[string]interface{})
	if !isOneShotComposeService(services, install.ServiceName) {
		return nil
	}
	name := installedComposeService(services, install.DockerCompose, install.ServiceName, install.App.Key)
	if name == "" || isOneShotComposeService(services, name) {
		return nil
	}
	job, _ := services[install.ServiceName].(map[string]interface{})
	install.ServiceName = name
	if job["restart"] == "always" || job["restart"] == "unless-stopped" {
		delete(job, "restart")
		content, err := yaml.Marshal(doc)
		if err != nil {
			return err
		}
		install.DockerCompose = string(content)
	}
	return nil
}

func getRestartPolicy(content, serviceName, appKey string) string {
	var doc map[string]interface{}
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		return ""
	}
	services, _ := doc["services"].(map[string]interface{})
	name := installedComposeService(services, content, serviceName, appKey)
	service, _ := services[name].(map[string]interface{})
	policy, _ := service["restart"].(string)
	return policy
}

func getMajorVersion(version string) string {
	parts := strings.Split(version, ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return version
}

func ignoreUpdate(installed model.AppInstall) bool {
	if installed.App.Type == "php" || installed.Status == constant.StatusInstalling {
		return true
	}
	ignores, _ := appIgnoreUpgradeRepo.List(appDetailRepo.WithAppId(installed.AppId), appIgnoreUpgradeRepo.WithScope("all"))
	if len(ignores) > 0 {
		return true
	}
	if installed.App.Key == constant.AppMysql {
		majorVersion := getMajorVersion(installed.Version)
		appDetails, _ := appDetailRepo.GetBy(appDetailRepo.WithAppId(installed.App.ID), repo.WithAvailableAppStatus())
		for _, appDetail := range appDetails {
			if strings.HasPrefix(appDetail.Version, majorVersion) && common.CompareVersion(appDetail.Version, installed.Version) {
				return false
			}
		}
		return true
	}
	if installed.App.Key == "sqlbot" {
		if common.CompareVersion("1.1.0", installed.Version) {
			return true
		}
	}
	return false
}

func RequestDownloadCallBack(downloadCallBackUrl string) {
	if downloadCallBackUrl == "" {
		return
	}
	_, _, _ = req_helper.HandleRequest(downloadCallBackUrl, http.MethodGet, constant.TimeOut5s)
}

func getAppTags(appID uint, lang string) ([]response.TagDTO, error) {
	appTags, err := appTagRepo.GetByAppId(appID)
	if err != nil {
		return nil, err
	}
	var tagIds []uint
	for _, at := range appTags {
		tagIds = append(tagIds, at.TagId)
	}
	tags, err := tagRepo.GetByIds(tagIds)
	if err != nil {
		return nil, err
	}
	var res []response.TagDTO
	for _, t := range tags {
		var translations = make(map[string]string)
		_ = json.Unmarshal([]byte(t.Translations), &translations)
		if name, ok := translations[lang]; ok {
			tagDTO := response.TagDTO{
				ID:   t.ID,
				Key:  t.Key,
				Name: name,
			}
			res = append(res, tagDTO)
		}
	}
	return res, nil
}

func prepareAppInstallSiteDirectory(app model.App, appDetail model.AppDetail, req request.AppInstallCreate, t *task.Task, hooks *AppInstallHooks) error {
	if hooks != nil && hooks.PrepareSiteDir != nil {
		return hooks.PrepareSiteDir(app, appDetail, req, t)
	}
	return handleSiteDir(app, appDetail, req, t)
}

func managesOpenrestySiteDirectory(app model.App, appDetail model.AppDetail) bool {
	return app.Key == "openresty" && (app.Resource == "remote" || app.Resource == "custom") && common.CompareVersion(appDetail.Version, "1.27")
}

func handleSiteDir(app model.App, appDetail model.AppDetail, req request.AppInstallCreate, t *task.Task) error {
	if managesOpenrestySiteDirectory(app, appDetail) {
		if dir, ok := req.Params["WEBSITE_DIR"]; ok {
			siteDir := dir.(string)
			if siteDir == "" || !strings.HasPrefix(siteDir, "/") {
				siteDir = path.Join(global.Dir.DataDir, dir.(string))
			}
			req.Params["WEBSITE_DIR"] = siteDir
			oldWebStePath, _ := settingRepo.GetValueByKey("WEBSITE_DIR")
			fileOp := files.NewFileOp()
			movePath := func(src, dst string) error {
				return cmd.NewCommandMgr().Run("mv", src, dst)
			}
			if oldWebStePath != "" && oldWebStePath != siteDir && fileOp.Stat(oldWebStePath) {
				t.Log(i18n.GetWithName("MoveSiteDir", siteDir))
				if fileOp.Stat(siteDir) {
					if fileOp.Stat(path.Join(siteDir, "conf.d")) {
						_ = movePath(path.Join(siteDir, "conf.d"), path.Join(siteDir, "conf.d.bak"))
					}
					if fileOp.Stat(path.Join(siteDir, "sites")) {
						_ = movePath(path.Join(siteDir, "sites"), path.Join(siteDir, "sites.bak"))
					}
					if err := movePath(path.Join(oldWebStePath, "sites"), path.Join(siteDir, "sites")); err != nil {
						return err
					}
					if err := movePath(path.Join(oldWebStePath, "conf.d"), path.Join(siteDir, "conf.d")); err != nil {
						return err
					}
				} else {
					err := movePath(oldWebStePath, siteDir)
					if err != nil {
						return err
					}
				}
				t.Log(i18n.GetMsgByKey("MoveSiteDirSuccess"))
			}
			if !fileOp.Stat(siteDir) {
				_ = fileOp.CreateDir(siteDir, constant.DirPerm)
				_ = fileOp.CreateDir(path.Join(siteDir, "conf.d"), constant.DirPerm)
			}
			err := settingRepo.UpdateOrCreate("WEBSITE_DIR", siteDir)
			if err != nil {
				return err
			}
			go RestartPHPRuntime()
		}
	}
	return nil
}

func handleOpenrestyFile(appInstall *model.AppInstall) error {
	websites, _ := websiteRepo.List()
	hasDefaultWebsite := false
	for _, website := range websites {
		if website.DefaultServer {
			hasDefaultWebsite = true
			break
		}
	}
	if err := handleSSLConfig(appInstall, hasDefaultWebsite, true); err != nil {
		return err
	}
	if len(websites) == 0 {
		return nil
	}
	if hasDefaultWebsite {
		if err := handleDefaultServer(appInstall); err != nil {
			return err
		}
	}
	return createAllWebsitesWAFConfig(websites)
}

func handleDefaultServer(appInstall *model.AppInstall) error {
	installDir := appInstall.GetPath()
	defaultConfigPath := path.Join(installDir, nginxModuleConfDir, "default", "00.default.conf")
	fileOp := files.NewFileOp()
	content, err := fileOp.GetContent(defaultConfigPath)
	if err != nil {
		return err
	}
	newContent := strings.ReplaceAll(string(content), "default_server", "")
	if err := fileOp.WriteFile(defaultConfigPath, strings.NewReader(newContent), constant.FilePerm); err != nil {
		return err
	}
	return nil
}

func handleSSLConfig(appInstall *model.AppInstall, hasDefaultWebsite bool, sslRejectHandshake bool) error {
	sslDir := path.Join(appInstall.GetPath(), nginxModuleConfDir, "ssl")
	fileOp := files.NewFileOp()
	if !fileOp.Stat(sslDir) {
		return errors.New("ssl dir not found")
	}
	hasDefaultSSL := fileOp.Stat(path.Join(sslDir, "fullchain.pem")) && fileOp.Stat(path.Join(sslDir, "privkey.pem")) && fileOp.Stat(path.Join(sslDir, "root_ssl.conf"))
	if !hasDefaultSSL {
		ca, _ := websiteCARepo.GetFirst(repo.WithByName("1Panel"))
		if ca.ID == 0 {
			global.LOG.Errorf("create openresty default ssl failed ca not found")
			return nil
		}
		caService := NewIWebsiteCAService()
		caRequest := request.WebsiteCAObtain{
			ID:      ca.ID,
			Domains: "localhost",
			KeyType: "RSA4096",
			Time:    99,
			Unit:    "year",
			Dir:     sslDir,
			PushDir: true,
		}
		websiteSSL, err := caService.ObtainSSL(caRequest)
		if err != nil {
			return err
		}
		defer func() {
			_ = NewIWebsiteSSLService().Delete([]uint{websiteSSL.ID})
		}()
	}
	defaultConfigPath := path.Join(appInstall.GetPath(), nginxModuleConfDir, "default", "00.default.conf")
	content, err := os.ReadFile(defaultConfigPath)
	if err != nil {
		return err
	}
	defaultConfig, err := parser.NewStringParser(string(content)).Parse()
	if err != nil {
		return err
	}
	defaultConfig.FilePath = defaultConfigPath
	defaultServer := defaultConfig.FindServers()[0]
	updateDefaultServer(defaultServer, appInstall.HttpPort, appInstall.HttpsPort, !hasDefaultWebsite, true)
	defaultServer.UpdateDirective("include", []string{"/usr/local/openresty/nginx/conf/ssl/root_ssl.conf"})
	defaultServer.UpdateDirective("http2", []string{"on"})
	if sslRejectHandshake {
		defaultServer.UpdateDirective("ssl_reject_handshake", []string{"on"})
	} else {
		defaultServer.RemoveDirective("ssl_reject_handshake", []string{})
	}
	if err = nginx.WriteConfig(defaultConfig, nginx.IndentedStyle); err != nil {
		return err
	}
	return nil
}

func SyncTags(remoteProperties dto.ExtraProperties) (err error) {
	tx, ctx := getTxAndContext()
	defer func() {
		if err != nil {
			tx.Rollback()
		}
	}()
	localTags, err := tagRepo.All()
	if err != nil {
		return err
	}
	localTagsMap := make(map[string]*model.Tag)
	for i := range localTags {
		localTagsMap[localTags[i].Key] = &localTags[i]
	}
	remoteTagsMap := make(map[string]*dto.Tag)
	for i := range remoteProperties.Tags {
		remoteTagsMap[remoteProperties.Tags[i].Key] = &remoteProperties.Tags[i]
	}

	for key, localTag := range localTagsMap {
		if _, exists := remoteTagsMap[key]; !exists {
			if err = tagRepo.DeleteByID(ctx, localTag.ID); err != nil {
				return err
			}
		}
	}

	for _, remoteTag := range remoteProperties.Tags {
		translations, _ := json.Marshal(remoteTag.Locales)

		if existTag, exists := localTagsMap[remoteTag.Key]; exists {
			if needsUpdate(existTag, remoteTag, string(translations)) {
				existTag.Name = remoteTag.Name
				existTag.Sort = remoteTag.Sort
				existTag.Translations = string(translations)

				if err = tagRepo.Save(ctx, existTag); err != nil {
					return err
				}
			}
		} else {
			newTag := &model.Tag{
				Key:          remoteTag.Key,
				Name:         remoteTag.Name,
				Sort:         remoteTag.Sort,
				Translations: string(translations),
			}
			if err = tagRepo.Create(ctx, newTag); err != nil {
				return err
			}
		}
	}

	if err = tx.Commit().Error; err != nil {
		return err
	}
	return nil
}

func needsUpdate(localTag *model.Tag, remoteTag dto.Tag, translations string) bool {
	return localTag.Name != remoteTag.Name ||
		localTag.Sort != remoteTag.Sort ||
		localTag.Translations != translations
}

func hasLinkDB(installID uint) bool {
	return hasLinkDBFromKeys(getAppInstallResourceKeys(installID))
}

func getAppInstallResourceKeys(installID uint) []string {
	resources, _ := appInstallResourceRepo.GetBy(appInstallResourceRepo.WithAppInstallId(installID))
	keys := make([]string, 0, len(resources))
	for _, resource := range resources {
		keys = append(keys, resource.Key)
	}
	return keys
}

func hasLinkDBFromKeys(resourceKeys []string) bool {
	hasDB := false
	if len(resourceKeys) > 0 {
		for _, resourceKey := range resourceKeys {
			if resourceKey == constant.AppPostgres || resourceKey == constant.AppMysql ||
				resourceKey == constant.AppMariaDB || resourceKey == constant.AppMysqlCluster ||
				resourceKey == constant.AppPostgresql || resourceKey == constant.AppPgvector || resourceKey == constant.AppPostgresqlCluster {
				hasDB = true
				break
			}
		}
	}
	return hasDB
}

func isEditCompose(installed model.AppInstall) bool {
	detail, _ := appDetailRepo.GetFirst(repo.WithByID(installed.AppDetailId))
	rawCompose, err := getUpgradeCompose(&installed, detail)
	if rawCompose == "" || err != nil {
		return false
	}
	equal, err := composeEqualExceptImage(rawCompose, installed.DockerCompose)
	if err != nil {
		return false
	}
	return !equal
}

func composeEqualExceptImage(expected, current string) (bool, error) {
	expectedCompose := make(map[string]interface{})
	if err := yaml.Unmarshal([]byte(expected), &expectedCompose); err != nil {
		return false, err
	}
	currentCompose := make(map[string]interface{})
	if err := yaml.Unmarshal([]byte(current), &currentCompose); err != nil {
		return false, err
	}
	removeComposeServiceImages(expectedCompose)
	removeComposeServiceImages(currentCompose)
	return reflect.DeepEqual(expectedCompose, currentCompose), nil
}

func removeComposeServiceImages(composeMap map[string]interface{}) {
	services, ok := composeMap["services"].(map[string]interface{})
	if !ok {
		return
	}
	for _, service := range services {
		serviceMap, ok := service.(map[string]interface{})
		if !ok {
			continue
		}
		delete(serviceMap, "image")
	}
}

func getAppVersions(key string, details []model.AppDetail) []string {
	var (
		versionsRaw []string
		versions    []string
	)
	hasLatest := false
	latestVersion := ""
	for _, detail := range details {
		if !canAccessVllmVersion(key, detail.Version) {
			continue
		}
		if key != "mssql" && strings.Contains(detail.Version, "latest") {
			hasLatest = true
			latestVersion = detail.Version
			continue
		}
		if key == "openresty" && !common.CompareAppVersion(detail.Version, "1.27") {
			continue
		}
		versionsRaw = append(versionsRaw, detail.Version)
	}
	if isAIGatewayApp(key) {
		sortAIGatewayVersions(versionsRaw)
		versions = versionsRaw
	} else {
		versions = sortAppVersions(key, versionsRaw)
	}
	if hasLatest {
		versions = append([]string{latestVersion}, versions...)
	}
	return versions
}
