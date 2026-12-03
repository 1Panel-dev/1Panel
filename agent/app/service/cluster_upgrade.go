package service

import (
	"bytes"
	"context"
	"errors"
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
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/client"
	"github.com/docker/docker/errdefs"
	"github.com/google/uuid"
)

const clusterUpgradeRecoveryMarker = ".1panel-upgrade-recovery"

type ClusterUpgradeRequest struct {
	InstallID              uint   `json:"installId" validate:"required"`
	DetailID               uint   `json:"detailId" validate:"required"`
	TaskID                 string `json:"taskID" validate:"required"`
	ExpectedVersion        string `json:"expectedVersion" validate:"required"`
	ExpectedTargetVersion  string `json:"expectedTargetVersion" validate:"required"`
	ExpectedIdentity       string `json:"expectedIdentity"`
	ExpectedSourceIdentity string `json:"expectedSourceIdentity"`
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
	series := 1
	if key == constant.AppMysqlCluster {
		series = 2
	}
	return slices.Equal(before[:series], after[:series]) && slices.Compare(after, before) > 0
}

func clusterUpgradeTemplateMatches(key, template, engine string) bool {
	base, role := clusterTemplateRole(template)
	if role == "" || clusterUpgradeNumbers(key, engine) == nil {
		return false
	}
	prefix := engine[:strings.LastIndexByte(engine, '.')]
	return base == engine || base == prefix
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
	_, role := clusterTemplateRole(install.Version)
	current := engine + "-" + role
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
	return upgradeInstallInScope(ctx, request.AppInstallUpgrade{
		InstallID: req.InstallID, DetailID: req.DetailID, TaskID: req.TaskID, PullImage: true,
	}, &req)
}

func ReadClusterUpgradeOptions(ctx context.Context, id uint) (ClusterUpgradeOptions, error) {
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
	if err := checkClusterUpgradeMember(install); err != nil {
		return ClusterUpgradeOptions{}, err
	}
	options, err := readClusterUpgradeRuntime(ctx, install)
	if err != nil {
		return ClusterUpgradeOptions{}, err
	}
	details, err := appDetailRepo.GetBy(appDetailRepo.WithAppId(install.AppId))
	if err != nil {
		return ClusterUpgradeOptions{}, err
	}
	options.Versions, err = clusterUpgradeVersions(install, options.Engine, details)
	return options, err
}

func checkClusterUpgradeMember(install model.AppInstall) error {
	if !constant.IsClusterApp(install.App.Key) {
		return buserr.New("ErrClusterUpgradeMember")
	}
	if err := guardClusterRestore(install); err != nil {
		return err
	}
	if err := guardClusterUpgradeRecovery(install); err != nil {
		return err
	}
	if install.Status != constant.StatusRunning {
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

func readClusterUpgradeRuntime(ctx context.Context, install model.AppInstall) (ClusterUpgradeOptions, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return ClusterUpgradeOptions{}, buserr.New("ErrClusterUpgradeMember")
	}
	defer cli.Close()
	info, err := inspectRunningClusterUpgradeContainer(ctx, cli, install)
	if err != nil {
		return ClusterUpgradeOptions{}, err
	}
	return clusterUpgradeRuntime(ctx, install, info, cli.DaemonHost())
}

func inspectRunningClusterUpgradeContainer(ctx context.Context, cli *client.Client, install model.AppInstall) (container.InspectResponse, error) {
	var info container.InspectResponse
	if install.ContainerName == "" || strings.ContainsAny(install.ContainerName, ", \r\n\t") {
		return info, buserr.New("ErrClusterUpgradeMember")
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
	db, err := newClusterDatabase(install)
	if err != nil {
		return ClusterUpgradeOptions{}, invalid
	}
	db.install.ContainerName, db.dockerHost = info.ID, dockerHost
	options := ClusterUpgradeOptions{Current: install.Version}
	_, dataPath := originalRestoreMount(install.App.Key)
	var roleMatches bool
	switch install.App.Key {
	case constant.AppMysqlCluster:
		value, err := db.mysql(ctx, "SELECT VERSION(), @@server_uuid, @@read_only, @@super_read_only, @@log_bin, @@datadir")
		fields := strings.Fields(value)
		if err != nil || len(fields) != 6 || filepath.Clean(fields[5]) != dataPath {
			return ClusterUpgradeOptions{}, invalid
		}
		options.Engine, _, _ = strings.Cut(fields[0], "-")
		options.Identity = fields[1]
		roleMatches = fields[2] == "0" && fields[3] == "0" && fields[4] == "1"
		if role == "slave" {
			status, legacy, err := mysqlClusterPasswordReplicaStatus(ctx, db, install.Version, db.env[clusterSQLPassword])
			if err != nil || strings.Count(status, ". row ") != 1 {
				return ClusterUpgradeOptions{}, invalid
			}
			replica := clusterPasswordStatusFields(status)
			options.SourceIdentity = replica["Source_UUID"]
			if legacy {
				options.SourceIdentity = replica["Master_UUID"]
			}
			roleMatches = fields[2] == "1" || fields[3] == "1"
		}
	case constant.AppPostgresqlCluster:
		value, err := db.postgres(ctx, "SELECT current_setting('server_version'), system_identifier, pg_is_in_recovery(), current_setting('data_directory') FROM pg_control_system()")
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
		status, err := db.redis(ctx, "INFO")
		if err != nil {
			return ClusterUpgradeOptions{}, invalid
		}
		directory, err := db.redis(ctx, "CONFIG", "GET", "dir")
		if err != nil || directory != "dir\n"+dataPath {
			return ClusterUpgradeOptions{}, invalid
		}
		fields := clusterPasswordStatusFields(status)
		options.Engine = fields["redis_version"]
		options.Identity = fields["run_id"]
		options.ReplicationIdentity = fields["master_replid"]
		roleMatches = fields["role"] == role && fields["loading"] == "0"
		if role == "slave" {
			options.SourceIdentity, options.ReplicationIdentity = options.ReplicationIdentity, ""
			roleMatches = roleMatches && fields["slave_read_only"] == "1"
		}
	}
	if !clusterUpgradeTemplateMatches(install.App.Key, install.Version, options.Engine) || !roleMatches || options.Identity == "" || role == "slave" && options.SourceIdentity == "" ||
		install.App.Key == constant.AppRedisCluster && role == "master" && options.ReplicationIdentity == "" {
		return ClusterUpgradeOptions{}, invalid
	}
	return options, nil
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
	db, err := newClusterDatabase(install)
	if err != nil {
		return invalid
	}
	db.install.ContainerName, db.dockerHost = info.ID, cli.DaemonHost()
	status, err := db.redis(ctx, "INFO")
	fields := clusterPasswordStatusFields(status)
	if err != nil || fields["process_id"] != "1" || fields["aof_enabled"] != "0" || fields["rdb_last_bgsave_status"] != "ok" ||
		fields["loading"] != "0" {
		return invalid
	}
	save, err := db.redis(ctx, "CONFIG", "GET", "save")
	if schedule, ok := strings.CutPrefix(save, "save\n"); err != nil || !ok || strings.TrimSpace(schedule) == "" {
		return invalid
	}
	filename, err := db.redis(ctx, "CONFIG", "GET", "dbfilename")
	if err != nil || filename != "dbfilename\ndump.rdb" {
		return invalid
	}
	shutdown, err := db.redis(ctx, "CONFIG", "GET", "shutdown-on-sigterm")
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
	var volumePath string
	switch install.App.Key {
	case constant.AppMysqlCluster:
		volumePath = "/var/lib/mysql"
	case constant.AppPostgresqlCluster:
		volumePath = "/var/lib/postgresql"
	default:
		return false
	}
	return emptyClusterUpgradeImageVolume(ctx, cli, info, mounts[volumePath])
}

func emptyClusterUpgradeImageVolume(ctx context.Context, cli *client.Client, info container.InspectResponse, actual container.MountPoint) bool {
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
	_, writeErr := file.WriteString(u.req.TaskID + "\n")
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
				!clusterUpgradeContainerMatchesService(probe, cli, info, u.candidate, project.Services[u.candidate.ServiceName]) {
				stop()
				return buserr.New("ErrClusterUpgradeLayout")
			}
			state, runtimeErr := clusterUpgradeRuntime(probe, u.candidate, info, cli.DaemonHost())
			if runtimeErr == nil && u.candidate.App.Key != constant.AppRedisCluster &&
				(state.Identity != u.cluster.Identity || state.SourceIdentity != u.cluster.SourceIdentity) {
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
