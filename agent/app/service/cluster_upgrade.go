package service

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/compose"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/distribution/reference"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/client"
	"github.com/docker/docker/errdefs"
	"github.com/docker/docker/pkg/stdcopy"
	"github.com/google/uuid"
)

const clusterUpgradeRecoveryMarker = ".1panel-upgrade-recovery"

var clusterUpgradeImageProbes = map[string]struct {
	engine  string
	command []string
}{
	constant.AppMysqlCluster:      {engine: "MySQL", command: []string{"mysqld", "--no-defaults", "--version"}},
	constant.AppPostgresqlCluster: {engine: "PostgreSQL", command: []string{"postgres", "--version"}},
	constant.AppRedisCluster:      {engine: "Redis", command: []string{"redis-server", "--version"}},
}

type ClusterUpgradeTarget struct {
	InstallID             uint   `json:"installId" validate:"required"`
	DetailID              uint   `json:"detailId" validate:"required"`
	ExpectedVersion       string `json:"expectedVersion" validate:"required"`
	ExpectedTargetVersion string `json:"expectedTargetVersion" validate:"required"`
}

type ClusterUpgradeRequest struct {
	ClusterUpgradeTarget
	TaskID                 string `json:"taskID" validate:"required"`
	ClusterTaskID          string `json:"clusterTaskID,omitempty"`
	ExpectedIdentity       string `json:"expectedIdentity"`
	ExpectedSourceIdentity string `json:"expectedSourceIdentity"`
	PreparedImageID        string `json:"preparedImageID,omitempty"`
}

type ClusterUpgradePreparedImage struct {
	InstallID  uint   `json:"installId"`
	Reference  string `json:"image"`
	TargetID   string `json:"targetImageID"`
	PreviousID string `json:"oldImageID"`
}

type clusterUpgradeImage struct {
	id      string
	version string
}

type ClusterUpgradeVersion struct {
	Version  string `json:"version"`
	DetailID uint   `json:"detailID"`
}

type ClusterUpgradeOptions struct {
	Current             string                  `json:"current"`
	Engine              string                  `json:"engine"`
	Identity            string                  `json:"identity"`
	ReplicationIdentity string                  `json:"replicationIdentity,omitempty"`
	SourceIdentity      string                  `json:"sourceIdentity,omitempty"`
	Versions            []ClusterUpgradeVersion `json:"versions"`
}

func clusterUpgradeNumbers(key, version string) []int {
	parts := strings.Split(version, ".")
	want := 3
	if key == constant.AppPostgresqlCluster {
		want = 2
	}
	if len(parts) != want {
		return nil
	}
	digits := make([]int, 0, want)
	for _, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 || strconv.Itoa(number) != part {
			return nil
		}
		digits = append(digits, number)
	}
	if digits[0] == 0 {
		return nil
	}
	return digits
}

func clusterTemplateRole(version string) (string, string) {
	base, role, ok := strings.Cut(version, "-")
	if !ok || (role != "master" && role != "slave") {
		return "", ""
	}
	return base, role
}

func clusterUpgradeSeriesSize(key string) int {
	if key == constant.AppMysqlCluster {
		return 2
	}
	return 1
}

func isClusterUpgradeVersion(key, current, candidate string) bool {
	if !constant.IsClusterApp(key) {
		return false
	}
	base, role := clusterTemplateRole(current)
	next, nextRole := clusterTemplateRole(candidate)
	if role == "" || role != nextRole {
		return false
	}
	before, after := clusterUpgradeNumbers(key, base), clusterUpgradeNumbers(key, next)
	if before == nil || after == nil {
		return false
	}
	series := clusterUpgradeSeriesSize(key)
	return slices.Equal(before[:series], after[:series]) && slices.Compare(after, before) > 0
}

func clusterUpgradeTemplateMatches(key, template, engine string) bool {
	base, role := clusterTemplateRole(template)
	engineVersion := clusterUpgradeNumbers(key, engine)
	if role == "" || engineVersion == nil {
		return false
	}
	if templateVersion := clusterUpgradeNumbers(key, base); templateVersion != nil {
		series := clusterUpgradeSeriesSize(key)
		return slices.Equal(templateVersion[:series], engineVersion[:series])
	}
	prefix := engine[:strings.LastIndexByte(engine, '.')]
	return base == prefix
}

func clusterUpgradeVersions(install model.AppInstall, engine string, details []model.AppDetail) ([]ClusterUpgradeVersion, error) {
	ignores, err := appIgnoreUpgradeRepo.List(appIgnoreUpgradeRepo.WithAppID(install.AppId))
	if err != nil {
		return nil, err
	}
	return filterClusterUpgradeVersions(install, engine, details, ignores), nil
}

func filterClusterUpgradeVersions(install model.AppInstall, engine string, details []model.AppDetail, ignores []model.AppIgnoreUpgrade) []ClusterUpgradeVersion {
	versions := make([]ClusterUpgradeVersion, 0)
	if !clusterUpgradeTemplateMatches(install.App.Key, install.Version, engine) {
		return versions
	}
	excluded := make(map[uint]bool, len(ignores))
	for _, ignore := range ignores {
		switch ignore.Scope {
		case "all":
			return versions
		case "version":
			excluded[ignore.AppDetailID] = true
		}
	}
	base, role := clusterTemplateRole(install.Version)
	current := engine + "-" + role
	if clusterUpgradeNumbers(install.App.Key, base) != nil {
		current = install.Version
	}
	for _, detail := range details {
		if detail.AppId == install.AppId && detail.ID != 0 && detail.Status == constant.AppNormal && !excluded[detail.ID] &&
			isClusterUpgradeVersion(install.App.Key, current, detail.Version) {
			versions = append(versions, ClusterUpgradeVersion{Version: detail.Version, DetailID: detail.ID})
		}
	}
	slices.SortStableFunc(versions, func(left, right ClusterUpgradeVersion) int {
		leftBase, _ := clusterTemplateRole(left.Version)
		rightBase, _ := clusterTemplateRole(right.Version)
		return slices.Compare(clusterUpgradeNumbers(install.App.Key, rightBase), clusterUpgradeNumbers(install.App.Key, leftBase))
	})
	return versions
}

func UpgradeClusterInstance(ctx context.Context, req ClusterUpgradeRequest) error {
	taskID, err := uuid.Parse(req.TaskID)
	if err != nil || taskID == uuid.Nil || taskID.String() != req.TaskID || req.InstallID == 0 || req.DetailID == 0 ||
		req.ExpectedVersion == "" || req.ExpectedTargetVersion == "" {
		return buserr.New("ErrClusterUpgradeRequest")
	}
	if req.ClusterTaskID != "" {
		parent, err := uuid.Parse(req.ClusterTaskID)
		if err != nil || parent == uuid.Nil || parent.String() != req.ClusterTaskID {
			return buserr.New("ErrClusterUpgradeRequest")
		}
	}
	if req.PreparedImageID != "" && !isClusterUpgradeImageID(req.PreparedImageID) {
		return buserr.New("ErrClusterUpgradeRequest")
	}
	return upgradeInstallInScope(ctx, request.AppInstallUpgrade{
		InstallID: req.InstallID, DetailID: req.DetailID, TaskID: req.TaskID, PullImage: req.PreparedImageID == "",
	}, &req)
}

func loadClusterUpgradeTarget(ctx context.Context, install model.AppInstall, target ClusterUpgradeTarget) (model.AppDetail, ClusterUpgradeOptions, string, error) {
	var detail model.AppDetail
	var runtime ClusterUpgradeOptions
	if err := checkClusterUpgradeMember(install); err != nil {
		return detail, runtime, "", err
	}
	if install.Version != target.ExpectedVersion {
		return detail, runtime, "", buserr.New("ErrClusterUpgradeTarget")
	}
	detail, err := GetAvailableAppDetail(repo.WithByID(target.DetailID), appDetailRepo.WithAppId(install.AppId))
	if err != nil {
		return detail, runtime, "", err
	}
	if detail.AppId != install.AppId || detail.Version != target.ExpectedTargetVersion {
		return detail, runtime, "", buserr.New("ErrClusterUpgradeTarget")
	}
	runtime, imageID, err := readClusterUpgradeRuntime(ctx, install)
	if err != nil {
		return detail, runtime, "", err
	}
	versions, err := clusterUpgradeVersions(install, runtime.Engine, []model.AppDetail{detail})
	if err == nil && len(versions) == 0 {
		err = buserr.New("ErrClusterUpgradeTarget")
	}
	return detail, runtime, imageID, err
}

func PrepareClusterUpgradeImages(ctx context.Context, targets []ClusterUpgradeTarget, pullImage bool) ([]ClusterUpgradePreparedImage, error) {
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cli.Close()
	images := make(map[string]clusterUpgradeImage)
	prepared := make([]ClusterUpgradePreparedImage, 0, len(targets))
	for _, target := range targets {
		item, err := prepareClusterMemberImage(ctx, cli, target, images, pullImage)
		if err != nil {
			global.LOG.Warnf("prepare cluster upgrade image for installation %d: %v", target.InstallID, err)
			return nil, err
		}
		prepared = append(prepared, item)
	}
	return prepared, nil
}

func prepareClusterMemberImage(ctx context.Context, cli *client.Client, target ClusterUpgradeTarget, images map[string]clusterUpgradeImage, pullImage bool) (ClusterUpgradePreparedImage, error) {
	var result ClusterUpgradePreparedImage
	unlock, err := lockClusterDataOperation(model.AppInstall{BaseModel: model.BaseModel{ID: target.InstallID}})
	if err != nil {
		return result, err
	}
	defer unlock()
	if err := task.CheckScopeTaskIsExecuting(task.TaskScopeApp, target.InstallID); err != nil {
		return result, err
	}
	install, err := appInstallRepo.GetSnapshot(ctx, target.InstallID)
	if err != nil {
		return result, err
	}
	detail, runtime, oldImageID, err := loadClusterUpgradeTarget(ctx, install, target)
	if err != nil {
		return result, err
	}
	if !isClusterUpgradeImageID(oldImageID) {
		return result, buserr.New("ErrClusterUpgradeRuntime")
	}
	upgrade := appUpgradeContext{
		cluster: &runtime, original: install, detail: detail,
		req: request.AppInstallUpgrade{DetailID: detail.ID},
	}
	defer upgrade.cleanup()
	project, err := upgrade.stageUpgradeConfiguration(nil)
	if err != nil {
		return result, err
	}
	service, err := upgrade.clusterUpgradeImageService(project)
	if err != nil {
		return result, err
	}
	prepared, ok := images[service.Image]
	if !ok {
		prepared, err = loadClusterUpgradeImage(ctx, cli, install.App.Key, service.Image, pullImage)
		if err != nil {
			return result, err
		}
		images[service.Image] = prepared
	}
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := upgrade.useClusterUpgradeImage(probe, service, prepared); err != nil {
		return result, err
	}
	return ClusterUpgradePreparedImage{
		InstallID: install.ID, Reference: service.Image, TargetID: prepared.id, PreviousID: oldImageID,
	}, nil
}

func loadClusterUpgradeImage(ctx context.Context, cli *client.Client, app, ref string, pullImage bool) (clusterUpgradeImage, error) {
	var pullErr error
	if pullImage {
		pullErr = docker.NewClientWithExist(cli).PullImageWithProcessContext(ctx, nil, ref)
	}
	if err := ctx.Err(); err != nil {
		return clusterUpgradeImage{}, err
	}
	probe, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	prepared, err := inspectClusterUpgradeImage(probe, cli, app, ref, "")
	if pullErr != nil {
		if err != nil {
			return clusterUpgradeImage{}, clusterUpgradeImageProbeError(app, ref, pullErr)
		}
		global.LOG.Warnf("using local cluster upgrade image %s after pull failed: %v", ref, pullErr)
	}
	return prepared, err
}

func isClusterUpgradeImageID(id string) bool {
	digest, ok := strings.CutPrefix(id, "sha256:")
	if !ok || len(digest) != 64 || digest != strings.ToLower(digest) {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

func RemoveClusterUpgradeImages(ctx context.Context, imageIDs []string) ([]string, error) {
	for _, id := range imageIDs {
		if !isClusterUpgradeImageID(id) {
			return nil, buserr.New("ErrClusterUpgradeRequest")
		}
	}
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cli.Close()
	return removeUnusedClusterUpgradeImages(ctx, cli, imageIDs)
}

type clusterUpgradeImageCleanupClient interface {
	ContainerList(context.Context, container.ListOptions) ([]container.Summary, error)
	ImageRemove(context.Context, string, image.RemoveOptions) ([]image.DeleteResponse, error)
}

func removeUnusedClusterUpgradeImages(ctx context.Context, cli clusterUpgradeImageCleanupClient, imageIDs []string) ([]string, error) {
	listOptions := container.ListOptions{All: true}
	containers, err := cli.ContainerList(ctx, listOptions)
	if err != nil {
		return nil, err
	}
	referenced := make(map[string]bool, len(containers))
	for _, item := range containers {
		referenced[item.ImageID] = true
	}
	var inUse []string
	var cleanupErr error
	for _, id := range imageIDs {
		if err := ctx.Err(); err != nil {
			return inUse, errors.Join(cleanupErr, err)
		}
		if referenced[id] {
			inUse = append(inUse, id)
			continue
		}
		if _, err := cli.ImageRemove(ctx, id, image.RemoveOptions{Force: false}); err != nil && !errdefs.IsNotFound(err) {
			if errdefs.IsConflict(err) {
				current, listErr := cli.ContainerList(ctx, listOptions)
				if listErr == nil && slices.ContainsFunc(current, func(item container.Summary) bool { return item.ImageID == id }) {
					inUse = append(inUse, id)
					continue
				}
			}
			global.LOG.Warnf("remove old cluster image %s: %v", id, err)
			cleanupErr = errors.Join(cleanupErr, buserr.WithNameAndErr("ErrClusterUpgradeImageCleanup", id, err))
		}
	}
	return inUse, cleanupErr
}

func ReadClusterUpgradeOptions(ctx context.Context, id uint) (ClusterUpgradeOptions, error) {
	return readClusterUpgradeOptions(ctx, id, false)
}

func ReadStoppedReplicaUpgradeCatalog(ctx context.Context, id uint) (ClusterUpgradeOptions, error) {
	return readClusterUpgradeOptions(ctx, id, true)
}

func readClusterUpgradeOptions(ctx context.Context, id uint, catalogOnly bool) (ClusterUpgradeOptions, error) {
	unlock, err := lockClusterDataOperation(model.AppInstall{BaseModel: model.BaseModel{ID: id}})
	if err != nil {
		return ClusterUpgradeOptions{}, err
	}
	defer unlock()
	if err := task.CheckScopeTaskIsExecuting(task.TaskScopeApp, id); err != nil {
		return ClusterUpgradeOptions{}, err
	}
	install, err := appInstallRepo.GetSnapshot(ctx, id)
	if err != nil {
		return ClusterUpgradeOptions{}, err
	}
	status := constant.StatusRunning
	if catalogOnly {
		status = constant.StatusStopped
	}
	if err := checkClusterUpgradeMemberStatus(install, status); err != nil {
		return ClusterUpgradeOptions{}, err
	}
	var options ClusterUpgradeOptions
	var engine string
	if catalogOnly {
		base, role := clusterTemplateRole(install.Version)
		if role != "slave" || clusterUpgradeNumbers(install.App.Key, base) == nil {
			return ClusterUpgradeOptions{}, buserr.New("ErrClusterUpgradeRuntime")
		}
		if err := validateClusterUpgradeContainerName(install.ContainerName); err != nil {
			return ClusterUpgradeOptions{}, err
		}
		options = ClusterUpgradeOptions{Current: install.Version}
		engine = base
	} else {
		options, _, err = readClusterUpgradeRuntime(ctx, install)
		if err != nil {
			return ClusterUpgradeOptions{}, err
		}
		engine = options.Engine
	}
	details, err := appDetailRepo.GetBy(appDetailRepo.WithAppId(install.AppId))
	if err != nil {
		return ClusterUpgradeOptions{}, err
	}
	options.Versions, err = clusterUpgradeVersions(install, engine, details)
	return options, err
}

func checkClusterUpgradeMember(install model.AppInstall) error {
	return checkClusterUpgradeMemberStatus(install, constant.StatusRunning)
}

func checkClusterUpgradeMemberStatus(install model.AppInstall, status string) error {
	if !constant.IsClusterApp(install.App.Key) {
		return buserr.New("ErrClusterUpgradeMember")
	}
	if err := guardClusterRestore(install); err != nil {
		return err
	}
	if err := guardClusterRestoreCredentials(install); err != nil {
		return err
	}
	if err := guardClusterUpgradeRecovery(install); err != nil {
		return err
	}
	if install.Status != status {
		return buserr.New("ErrClusterUpgradeMember")
	}
	return nil
}

func guardClusterUpgradeRecovery(install model.AppInstall) error {
	_, err := os.Lstat(filepath.Join(install.GetPath(), clusterUpgradeRecoveryMarker))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return buserr.New("ErrClusterUpgradeRecoveryRequired")
}

func readClusterUpgradeRecovery(install model.AppInstall) (required bool, taskID string) {
	const markerSize = 2 * (36 + 1)
	dir := install.GetPath()
	info, err := os.Lstat(filepath.Join(dir, clusterUpgradeRecoveryMarker))
	if errors.Is(err, os.ErrNotExist) {
		return false, ""
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() != markerSize {
		return true, ""
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return true, ""
	}
	defer root.Close()
	file, err := root.Open(clusterUpgradeRecoveryMarker)
	if err != nil {
		return true, ""
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, markerSize+1))
	if err != nil || len(content) != markerSize {
		return true, ""
	}
	_, parent, _ := strings.Cut(string(content), "\n")
	taskID, _ = strings.CutSuffix(parent, "\n")
	id, err := uuid.Parse(taskID)
	if err != nil || id == uuid.Nil || id.String() != taskID {
		return true, ""
	}
	return true, taskID
}

func readClusterUpgradeRuntime(ctx context.Context, install model.AppInstall) (ClusterUpgradeOptions, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return ClusterUpgradeOptions{}, "", buserr.New("ErrClusterUpgradeMember")
	}
	defer cli.Close()
	info, err := inspectRunningClusterUpgradeContainer(ctx, cli, install)
	if err != nil {
		return ClusterUpgradeOptions{}, "", err
	}
	options, err := clusterUpgradeRuntime(ctx, install, info, cli.DaemonHost())
	return options, info.Image, err
}

func validateClusterUpgradeContainerName(name string) error {
	if strings.Contains(name, ",") {
		return buserr.New("ErrClusterUpgradeMultipleContainers")
	}
	if name == "" || strings.ContainsAny(name, " \r\n\t") {
		return buserr.New("ErrClusterUpgradeMember")
	}
	return nil
}

func inspectRunningClusterUpgradeContainer(ctx context.Context, cli *client.Client, install model.AppInstall) (container.InspectResponse, error) {
	if err := validateClusterUpgradeContainerName(install.ContainerName); err != nil {
		return container.InspectResponse{}, err
	}
	info, err := cli.ContainerInspect(ctx, install.ContainerName)
	if err != nil || info.ContainerJSONBase == nil || info.ID == "" || info.Config == nil || info.HostConfig == nil || info.State == nil ||
		!info.State.Running || info.State.Restarting || info.State.Paused || info.State.Dead {
		return info, buserr.New("ErrClusterUpgradeMember")
	}
	return info, nil
}

func clusterUpgradeRuntime(ctx context.Context, install model.AppInstall, info container.InspectResponse, dockerHost string) (ClusterUpgradeOptions, error) {
	invalid := buserr.New("ErrClusterUpgradeRuntime")
	_, role := clusterTemplateRole(install.Version)
	if role == "" {
		return ClusterUpgradeOptions{}, invalid
	}
	prefix := map[string]string{
		constant.AppMysqlCluster: "MYSQL", constant.AppPostgresqlCluster: "POSTGRESQL", constant.AppRedisCluster: "REDIS",
	}[install.App.Key]
	if !containsRestoreEnv(info.Config.Env, prefix+"_REPLICATION_MODE="+role) {
		return ClusterUpgradeOptions{}, invalid
	}
	db, err := repo.NewClusterDatabase(install)
	if err != nil {
		return ClusterUpgradeOptions{}, invalid
	}
	db = db.WithContainer(info.ID, dockerHost)
	options := ClusterUpgradeOptions{Current: install.Version}
	_, dataPath := originalRestoreMount(install.App.Key)
	var roleMatches bool
	switch install.App.Key {
	case constant.AppMysqlCluster:
		probeError := invalid
		if role == "slave" && info.State != nil && info.State.Health != nil && info.State.Health.Status == container.Starting {
			probeError = buserr.WithName("ErrClusterUpgradeReplicaNotReady", install.Name)
		}
		value, err := db.MySQLRuntime(ctx)
		if err != nil {
			return ClusterUpgradeOptions{}, probeError
		}
		fields := strings.Fields(value)
		if len(fields) != 6 || filepath.Clean(fields[5]) != dataPath {
			return ClusterUpgradeOptions{}, invalid
		}
		options.Engine, _, _ = strings.Cut(fields[0], "-")
		options.Identity = fields[1]
		roleMatches = fields[2] == "0" && fields[3] == "0" && fields[4] == "1"
		if role == "slave" {
			roleMatches = fields[2] == "1" || fields[3] == "1"
			if !roleMatches {
				return ClusterUpgradeOptions{}, probeError
			}
			status, legacy, err := db.MySQLReplicaStatus(ctx, install.Version, db.AdminPassword())
			if err != nil {
				return ClusterUpgradeOptions{}, probeError
			}
			if status != "" && strings.Count(status, ". row ") != 1 {
				return ClusterUpgradeOptions{}, invalid
			}
			replica := repo.ParseClusterStatusFields(status)
			options.SourceIdentity = replica["Source_UUID"]
			if legacy {
				options.SourceIdentity = replica["Master_UUID"]
			}
		}
	case constant.AppPostgresqlCluster:
		value, err := db.PostgresRuntime(ctx)
		fields := strings.Split(value, "|")
		if err != nil || len(fields) != 4 || filepath.Clean(fields[3]) != filepath.Join(dataPath, "data") {
			return ClusterUpgradeOptions{}, invalid
		}
		options.Engine, _, _ = strings.Cut(fields[0], " ")
		options.Identity = fields[1]
		roleMatches = fields[2] == "f"
		if role == "slave" {
			options.SourceIdentity = fields[1]
			roleMatches = fields[2] == "t"
		}
	case constant.AppRedisCluster:
		fields, err := db.RedisInfo(ctx, db.AdminPassword())
		if err != nil {
			return ClusterUpgradeOptions{}, invalid
		}
		directory, err := db.RedisConfig(ctx, db.AdminPassword(), "dir")
		if err != nil || directory != "dir\n"+dataPath {
			return ClusterUpgradeOptions{}, invalid
		}
		options.Engine = fields["redis_version"]
		options.Identity = fields["run_id"]
		options.ReplicationIdentity = fields["master_replid"]
		roleMatches = fields["role"] == role && fields["loading"] == "0"
		if role == "slave" {
			options.SourceIdentity, options.ReplicationIdentity = options.ReplicationIdentity, ""
			roleMatches = roleMatches && fields["slave_read_only"] == "1"
		}
	}
	if !clusterUpgradeTemplateMatches(install.App.Key, install.Version, options.Engine) || !roleMatches || options.Identity == "" ||
		install.App.Key == constant.AppRedisCluster && role == "master" && options.ReplicationIdentity == "" {
		return ClusterUpgradeOptions{}, invalid
	}
	if role == "slave" && options.SourceIdentity == "" {
		if install.App.Key == constant.AppMysqlCluster {
			return ClusterUpgradeOptions{}, buserr.WithName("ErrClusterUpgradeReplicaNotReady", install.Name)
		}
		return ClusterUpgradeOptions{}, invalid
	}
	return options, nil
}

func (u *appUpgradeContext) prepareClusterUpgradeImage(ctx context.Context, project *types.Project) error {
	app := u.candidate.App.Key
	target, err := u.clusterUpgradeImageService(project)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return clusterUpgradeImageProbeError(app, target.Image, err)
	}
	defer cli.Close()
	prepared, err := inspectClusterUpgradeImage(ctx, cli, app, target.Image, u.preparedImageID)
	if err != nil {
		return err
	}
	return u.useClusterUpgradeImage(ctx, target, prepared)
}

func (u *appUpgradeContext) clusterUpgradeImageService(project *types.Project) (types.ServiceConfig, error) {
	target := project.Services[u.candidate.ServiceName]
	if len(project.Services) != 1 || target.Image == "" || target.Build != nil {
		return types.ServiceConfig{}, buserr.New("ErrClusterUpgradeLayout")
	}
	return target, nil
}

func inspectClusterUpgradeImage(ctx context.Context, cli *client.Client, app, ref, expectedID string) (clusterUpgradeImage, error) {
	image, err := cli.ImageInspect(ctx, ref)
	if err != nil {
		return clusterUpgradeImage{}, clusterUpgradeImageProbeError(app, ref, err)
	}
	if !isClusterUpgradeImageID(image.ID) || (expectedID != "" && image.ID != expectedID) {
		return clusterUpgradeImage{}, clusterUpgradeImageProbeError(app, ref, fmt.Errorf("unexpected image ID %q", image.ID))
	}
	version, err := probeClusterImageVersion(ctx, cli, app, image.ID)
	if err != nil {
		return clusterUpgradeImage{}, clusterUpgradeImageProbeError(app, ref, err)
	}
	return clusterUpgradeImage{id: image.ID, version: version}, nil
}

func (u *appUpgradeContext) useClusterUpgradeImage(ctx context.Context, target types.ServiceConfig, prepared clusterUpgradeImage) error {
	if err := validateClusterUpgradeImageVersion(u.candidate.App.Key, u.candidate.Version, u.cluster.Engine, prepared.version, target.Image); err != nil {
		return err
	}
	mayPull := clusterUpgradeMayPullImage(target)
	if u.preparedImageID != "" || mayPull {
		u.clusterImageNoPull = compose.SupportsUpPullPolicy(ctx)
	}
	if mayPull && !u.clusterImageNoPull {
		return buserr.New("ErrClusterUpgradeComposePullPolicy")
	}
	u.clusterImageID = prepared.id
	u.clusterImageVersion = prepared.version
	return nil
}

func validateClusterUpgradeImageVersion(app, template, current, target, image string) error {
	if target == current && clusterUpgradeTemplateMatches(app, template, target) {
		return nil
	}
	expected, role := clusterTemplateRole(template)
	if target != expected {
		return buserr.WithMap("ErrClusterUpgradeImageVersion", map[string]interface{}{
			"engine": clusterUpgradeImageProbes[app].engine, "image": image, "expected": expected, "actual": target,
		}, nil)
	}
	if !isClusterUpgradeVersion(app, current+"-"+role, template) {
		return buserr.New("ErrClusterUpgradeTarget")
	}
	return nil
}

func clusterUpgradeMayPullImage(target types.ServiceConfig) bool {
	switch target.PullPolicy {
	case types.PullPolicyNever:
		return false
	case "", types.PullPolicyMissing, types.PullPolicyIfNotPresent:
	default:
		return true
	}
	image, err := reference.ParseAnyReference(target.Image)
	if err != nil {
		return true
	}
	if _, pinned := image.(reference.Digested); pinned {
		return false
	}
	tagged, ok := image.(reference.Tagged)
	return !ok || tagged.Tag() == "latest"
}

func clusterUpgradeImageProbeError(app, image string, err error) error {
	return buserr.WithMap("ErrClusterUpgradeImageProbe", map[string]interface{}{
		"engine": clusterUpgradeImageProbes[app].engine, "image": image,
	}, err)
}

func probeClusterImageVersion(ctx context.Context, cli *client.Client, app, imageID string) (version string, err error) {
	probe, ok := clusterUpgradeImageProbes[app]
	if !ok {
		return "", errors.New("unsupported cluster application")
	}
	created, err := cli.ContainerCreate(ctx, &container.Config{
		Image: imageID, Entrypoint: probe.command[:1], Cmd: probe.command[1:],
		Healthcheck: &container.HealthConfig{Test: []string{"NONE"}},
	}, &container.HostConfig{
		NetworkMode: "none", ReadonlyRootfs: true, CapDrop: []string{"ALL"},
		SecurityOpt: []string{"no-new-privileges"}, LogConfig: container.LogConfig{Type: "json-file"},
	}, nil, nil, "")
	if err != nil {
		return "", err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		removeErr := cli.ContainerRemove(cleanup, created.ID, container.RemoveOptions{Force: true, RemoveVolumes: true})
		if removeErr != nil && !errdefs.IsNotFound(removeErr) {
			err = errors.Join(err, removeErr)
		}
	}()
	if err := cli.ContainerStart(ctx, created.ID, container.StartOptions{}); err != nil {
		return "", err
	}
	status, waitErr := cli.ContainerWait(ctx, created.ID, container.WaitConditionNotRunning)
	select {
	case err := <-waitErr:
		return "", err
	case result := <-status:
		if result.StatusCode != 0 || result.Error != nil {
			return "", fmt.Errorf("%s version probe exited with status %d", probe.engine, result.StatusCode)
		}
	}
	logs, err := cli.ContainerLogs(ctx, created.ID, container.LogsOptions{ShowStdout: true, ShowStderr: true})
	if err != nil {
		return "", err
	}
	defer logs.Close()
	var output bytes.Buffer
	if _, err := stdcopy.StdCopy(&output, &output, io.LimitReader(logs, 64<<10)); err != nil {
		return "", err
	}
	version = clusterImageVersionFromOutput(app, output.String())
	if version == "" {
		return "", fmt.Errorf("%s version missing from probe output", probe.engine)
	}
	return version, nil
}

func clusterImageVersionFromOutput(app, output string) string {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		var version string
		switch app {
		case constant.AppMysqlCluster:
			if filepath.Base(fields[0]) == "mysqld" && fields[1] == "Ver" {
				version, _, _ = strings.Cut(fields[2], "-")
			}
		case constant.AppPostgresqlCluster:
			if filepath.Base(fields[0]) == "postgres" && fields[1] == "(PostgreSQL)" {
				version = fields[2]
			}
		case constant.AppRedisCluster:
			if fields[0] == "Redis" && fields[1] == "server" && strings.HasPrefix(fields[2], "v=") {
				version = strings.TrimPrefix(fields[2], "v=")
			}
		}
		if clusterUpgradeNumbers(app, version) != nil {
			return version
		}
	}
	return ""
}

func (u *appUpgradeContext) validateClusterUpgradeLayout(ctx context.Context) error {
	invalid := buserr.New("ErrClusterUpgradeLayout")
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return invalid
	}
	defer cli.Close()
	info, err := inspectRunningClusterUpgradeContainer(ctx, cli, u.original)
	if err != nil {
		return err
	}
	state, err := clusterUpgradeRuntime(ctx, u.original, info, cli.DaemonHost())
	if err != nil {
		return err
	}
	if state.Engine != u.cluster.Engine || state.Identity != u.cluster.Identity ||
		state.SourceIdentity != u.cluster.SourceIdentity || state.ReplicationIdentity != u.cluster.ReplicationIdentity {
		return buserr.New("ErrClusterUpgradeRuntime")
	}
	composePath, envPath := u.original.GetComposePath(), u.original.GetEnvPath()
	for _, filename := range []string{composePath, envPath} {
		stat, err := os.Lstat(filename)
		if err != nil || !stat.Mode().IsRegular() {
			return invalid
		}
	}
	composeData, err := os.ReadFile(composePath)
	if err != nil {
		return invalid
	}
	envData, err := os.ReadFile(envPath)
	if err != nil || !bytes.Equal(envData, u.oldEnvContent) {
		return invalid
	}
	project := info.Config.Labels["com.docker.compose.project"]
	service := info.Config.Labels[composeServiceLabel]
	if project == "" || service == "" || service != u.original.ServiceName || service != u.candidate.ServiceName {
		return invalid
	}
	if filepath.Clean(info.Config.Labels["com.docker.compose.project.working_dir"]) != filepath.Clean(u.original.GetPath()) {
		return invalid
	}
	if info.Config.Labels["com.docker.compose.project.config_files"] != composePath {
		return invalid
	}
	before, err := docker.GetComposeProject(project, u.original.GetPath(), composeData, envData, false)
	if err != nil {
		return invalid
	}
	after, err := docker.GetComposeProject(project, u.original.GetPath(), []byte(u.candidate.DockerCompose), u.envContent, false)
	if err != nil {
		return invalid
	}
	if !safeClusterUpgradeLayout(ctx, cli, info, u.original, project, before, after) {
		return invalid
	}
	imageRef := after.Services[service].Image
	image, err := cli.ImageInspect(ctx, imageRef)
	if err != nil || image.ID == "" || image.ID != u.clusterImageID {
		return clusterUpgradeImageProbeError(u.original.App.Key, imageRef, err)
	}
	if u.original.App.Key == constant.AppRedisCluster && state.ReplicationIdentity != "" {
		if err := validateRedisUpgradePersistence(ctx, cli, u.original, info); err != nil {
			return err
		}
		u.redisPrimary = &info
	}
	u.clusterProject = project
	return nil
}

func validateRedisUpgradePersistence(ctx context.Context, cli *client.Client, install model.AppInstall, info container.InspectResponse) error {
	invalid := buserr.New("ErrClusterUpgradePersistence")
	if !redisUpgradeUsesSIGTERM(info.Config.StopSignal) {
		return invalid
	}
	if err := validateRedisRestoreConfig(filepath.Join(install.GetPath(), "conf", "redis.conf")); err != nil {
		return invalid
	}
	db, err := repo.NewClusterDatabase(install)
	if err != nil {
		return invalid
	}
	db = db.WithContainer(info.ID, cli.DaemonHost())
	password := db.AdminPassword()
	fields, err := db.RedisInfo(ctx, password)
	if err != nil || fields["process_id"] != "1" || fields["aof_enabled"] != "0" || fields["rdb_last_bgsave_status"] != "ok" ||
		fields["loading"] != "0" {
		return invalid
	}
	save, err := db.RedisConfig(ctx, password, "save")
	if schedule, ok := strings.CutPrefix(save, "save\n"); err != nil || !ok || strings.TrimSpace(schedule) == "" {
		return invalid
	}
	filename, err := db.RedisConfig(ctx, password, "dbfilename")
	if err != nil || filename != "dbfilename\ndump.rdb" {
		return invalid
	}
	shutdown, err := db.RedisConfig(ctx, password, "shutdown-on-sigterm")
	if err != nil || !redisUpgradeSafeShutdownOptions(shutdown) {
		return invalid
	}
	return nil
}

func redisUpgradeUsesSIGTERM(signal string) bool {
	switch strings.ToUpper(signal) {
	case "", "SIGTERM", "TERM", "15":
		return true
	default:
		return false
	}
}

func redisUpgradeSafeShutdownOptions(output string) bool {
	if output == "" {
		return true
	}
	fields := strings.Fields(output)
	if len(fields) == 0 || fields[0] != "shutdown-on-sigterm" {
		return false
	}
	for _, field := range fields[1:] {
		switch field {
		case "default", "save", "now":
		default:
			return false
		}
	}
	return true
}

func (u *appUpgradeContext) stopRedisUpgradePrimary(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return err
	}
	defer cli.Close()
	rdb := filepath.Join(u.original.GetPath(), "data", "dump.rdb")
	before, err := os.Lstat(rdb)
	if err != nil && !os.IsNotExist(err) || before != nil && !before.Mode().IsRegular() {
		return buserr.New("ErrClusterUpgradePersistence")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := u.markClusterUpgradeRecovery(); err != nil {
		return err
	}
	u.stopAttempted = true
	u.redisStopUnconfirmed = true
	if err := stopRedisUpgradeContainer(ctx, cli, u.redisPrimary.ID); err != nil {
		return errors.Join(buserr.New("ErrClusterUpgradePersistence"), err)
	}
	if err := u.verifyStoppedRedisUpgradePrimary(ctx, cli); err != nil {
		return err
	}
	if !redisUpgradeReplacedRDB(rdb, before) {
		return buserr.New("ErrClusterUpgradePersistence")
	}
	u.redisStopUnconfirmed = false
	return nil
}

func redisUpgradeReplacedRDB(path string, before os.FileInfo) bool {
	after, err := os.Lstat(path)
	return err == nil && after.Mode().IsRegular() && after.Size() > 0 && (before == nil || !os.SameFile(before, after))
}

func stopRedisUpgradeContainer(ctx context.Context, cli *client.Client, id string) error {
	noForcedKill := -1
	return cli.ContainerStop(ctx, id, container.StopOptions{Timeout: &noForcedKill})
}

func (u *appUpgradeContext) verifyStoppedRedisUpgradePrimary(ctx context.Context, cli *client.Client) error {
	info, err := cli.ContainerInspect(ctx, u.redisPrimary.ID)
	if err != nil {
		return errors.Join(buserr.New("ErrClusterUpgradePersistence"), err)
	}
	if !redisUpgradeStoppedCleanly(*u.redisPrimary, info) {
		return buserr.New("ErrClusterUpgradePersistence")
	}
	return nil
}

func redisUpgradeStoppedCleanly(before, after container.InspectResponse) bool {
	if before.ContainerJSONBase == nil || before.State == nil || after.ContainerJSONBase == nil || after.State == nil {
		return false
	}
	state := after.State
	return before.ID == after.ID && before.RestartCount == after.RestartCount && before.State.StartedAt != "" &&
		state.StartedAt == before.State.StartedAt && state.FinishedAt != "" && state.FinishedAt != before.State.FinishedAt &&
		state.Status == "exited" && !state.Running && !state.Paused && !state.Restarting && !state.Dead &&
		!state.OOMKilled && state.ExitCode == 0 && state.Error == ""
}

func (u *appUpgradeContext) removeStoppedRedisUpgradePrimary(ctx context.Context) error {
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return err
	}
	defer cli.Close()
	if err := u.verifyStoppedRedisUpgradePrimary(ctx, cli); err != nil {
		return err
	}
	return cli.ContainerRemove(ctx, u.redisPrimary.ID, container.RemoveOptions{})
}

func (u *appUpgradeContext) stopFailedRedisUpgradeTarget() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return err
	}
	defer cli.Close()
	info, err := cli.ContainerInspect(ctx, u.candidate.ContainerName)
	if errdefs.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.ContainerJSONBase == nil || info.ID == "" || info.Config == nil || info.State == nil ||
		info.Config.Labels["com.docker.compose.project"] != u.clusterProject ||
		info.Config.Labels[composeServiceLabel] != u.candidate.ServiceName {
		return buserr.New("ErrClusterUpgradeLayout")
	}
	if !info.State.Running && !info.State.Restarting {
		return nil
	}
	if !redisUpgradeUsesSIGTERM(info.Config.StopSignal) {
		return buserr.New("ErrClusterUpgradePersistence")
	}
	return stopRedisUpgradeContainer(ctx, cli, info.ID)
}

func safeClusterUpgradeLayout(ctx context.Context, cli *client.Client, info container.InspectResponse, install model.AppInstall, project string, before, after *types.Project) bool {
	if before.Name != project || after.Name != project || len(before.Services) != 1 || len(after.Services) != 1 {
		return false
	}
	source, ok := before.Services[install.ServiceName]
	target, found := after.Services[install.ServiceName]
	if !ok || !found || source.ContainerName != install.ContainerName || target.ContainerName != install.ContainerName ||
		target.Image == "" || target.Build != nil || source.NetworkMode != target.NetworkMode ||
		!reflect.DeepEqual(source.Networks, target.Networks) || !reflect.DeepEqual(before.Networks, after.Networks) ||
		!reflect.DeepEqual(source.Environment, target.Environment) || !reflect.DeepEqual(source.Volumes, target.Volumes) {
		return false
	}
	if !maps.Equal(clusterPasswordComposePortBindings(source.Ports), clusterPasswordComposePortBindings(target.Ports)) {
		return false
	}
	return clusterUpgradeContainerMatchesService(ctx, cli, info, install, target)
}

func clusterUpgradeContainerMatchesService(ctx context.Context, cli *client.Client, info container.InspectResponse, install model.AppInstall, service types.ServiceConfig) bool {
	for key, value := range service.Environment {
		if value == nil || !containsRestoreEnv(info.Config.Env, key+"="+*value) {
			return false
		}
	}
	bindings, ok := clusterPasswordDockerPortBindings(info.HostConfig)
	if !ok || !maps.Equal(bindings, clusterPasswordComposePortBindings(service.Ports)) {
		return false
	}
	return clusterUpgradeMountsMatch(ctx, cli, info, service.Volumes, install)
}

func clusterUpgradeMountsMatch(ctx context.Context, cli *client.Client, info container.InspectResponse, planned []types.ServiceVolumeConfig, install model.AppInstall) bool {
	dataDir, dataTarget := originalRestoreMount(install.App.Key)
	expected, err := filepath.EvalSymlinks(filepath.Join(install.GetPath(), dataDir))
	if err != nil {
		return false
	}
	mounts := make(map[string]container.MountPoint, len(info.Mounts))
	for _, actual := range info.Mounts {
		if _, exists := mounts[actual.Destination]; exists {
			return false
		}
		mounts[actual.Destination] = actual
	}
	hasData := false
	for _, spec := range planned {
		actual, ok := mounts[spec.Target]
		if !ok || actual.Type != mount.TypeBind || spec.Type != "bind" || actual.RW == spec.ReadOnly {
			return false
		}
		source, err := filepath.EvalSymlinks(actual.Source)
		if err != nil {
			return false
		}
		configured, err := filepath.EvalSymlinks(spec.Source)
		if err != nil || source != configured {
			return false
		}
		if spec.Target == dataTarget && source == expected && actual.RW {
			hasData = true
		}
		delete(mounts, spec.Target)
	}
	if !hasData {
		return false
	}
	if len(mounts) == 0 {
		return true
	}
	if len(mounts) != 1 {
		return false
	}
	volumePath := clusterImageVolumeTarget(install.App.Key)
	return volumePath != "" && emptyClusterImageVolume(ctx, cli, info, mounts[volumePath])
}

func clusterImageVolumeTarget(app string) string {
	switch app {
	case constant.AppMysqlCluster:
		return "/var/lib/mysql"
	case constant.AppPostgresqlCluster:
		return "/var/lib/postgresql"
	default:
		return ""
	}
}

func emptyClusterImageVolume(ctx context.Context, cli *client.Client, info container.InspectResponse, actual container.MountPoint) bool {
	if actual.Type != mount.TypeVolume || actual.Name == "" || actual.Driver != "local" || actual.Source == "" ||
		!strings.HasPrefix(cli.DaemonHost(), "unix://") || len(info.HostConfig.VolumesFrom) != 0 {
		return false
	}
	for _, spec := range info.HostConfig.Mounts {
		if filepath.Clean(spec.Target) == actual.Destination {
			return false
		}
	}
	for _, bind := range info.HostConfig.Binds {
		_, destination, hasSource := strings.Cut(bind, ":")
		if !hasSource {
			destination = bind
		}
		target, _, _ := strings.Cut(destination, ":")
		if filepath.Clean(target) == actual.Destination {
			return false
		}
	}
	image, err := cli.ImageInspect(ctx, info.Image)
	if err != nil || image.Config == nil {
		return false
	}
	if _, declared := image.Config.Volumes[actual.Destination]; !declared {
		return false
	}
	volume, err := cli.VolumeInspect(ctx, actual.Name)
	if err != nil || volume.Driver != "local" || volume.Scope != "local" || len(volume.Options) != 0 || volume.Mountpoint != actual.Source {
		return false
	}
	if _, anonymous := volume.Labels["com.docker.volume.anonymous"]; !anonymous {
		return false
	}
	stat, err := os.Lstat(actual.Source)
	if err != nil || !stat.IsDir() {
		return false
	}
	entries, err := os.ReadDir(actual.Source)
	return err == nil && len(entries) == 0
}

func (u *appUpgradeContext) markClusterUpgradeRecovery() error {
	filename := filepath.Join(u.original.GetPath(), clusterUpgradeRecoveryMarker)
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	marker := u.req.TaskID + "\n"
	if u.clusterTaskID != "" {
		marker += u.clusterTaskID + "\n"
	}
	_, writeErr := file.WriteString(marker)
	err = errors.Join(writeErr, file.Sync(), file.Close())
	if err != nil {
		return errors.Join(err, os.Remove(filename))
	}
	return nil
}

func (u *appUpgradeContext) waitForClusterUpgradeTarget(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	project, err := docker.GetComposeProject(u.clusterProject, u.original.GetPath(), []byte(u.candidate.DockerCompose), u.envContent, false)
	if err != nil {
		return buserr.New("ErrClusterUpgradeLayout")
	}
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return buserr.New("ErrClusterUpgradeMember")
	}
	defer cli.Close()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		probe, stop := context.WithTimeout(ctx, 8*time.Second)
		info, err := inspectRunningClusterUpgradeContainer(probe, cli, u.candidate)
		if err == nil {
			if info.Config.Labels["com.docker.compose.project"] != project.Name ||
				info.Config.Labels[composeServiceLabel] != u.candidate.ServiceName ||
				info.Image != u.clusterImageID ||
				!clusterUpgradeContainerMatchesService(probe, cli, info, u.candidate, project.Services[u.candidate.ServiceName]) {
				stop()
				return buserr.New("ErrClusterUpgradeLayout")
			}
			state, runtimeErr := clusterUpgradeRuntime(probe, u.candidate, info, cli.DaemonHost())
			if runtimeErr == nil && (state.Engine != u.clusterImageVersion ||
				(u.candidate.App.Key != constant.AppRedisCluster &&
					(state.Identity != u.cluster.Identity || state.SourceIdentity != u.cluster.SourceIdentity))) {
				stop()
				return buserr.New("ErrClusterUpgradeRuntime")
			}
			err = runtimeErr
		}
		stop()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				return ctx.Err()
			}
			return buserr.New("ErrClusterUpgradeRuntime")
		case <-ticker.C:
		}
	}
}
