package service

import (
	"archive/tar"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/i18n"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/1Panel-dev/1Panel/agent/utils/dockerhub"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/build"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/registry"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/stdcopy"
	"github.com/docker/go-connections/nat"
	"github.com/gin-gonic/gin"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
)

type ContainerService struct{}

var containerLogAnsiRegex = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]|\x1b=|\x1b>")

type IContainerService interface {
	Page(ctx context.Context, req dto.PageContainer) (int64, interface{}, error)
	List() []dto.ContainerOptions
	ListByImage(imageName string) []dto.ContainerOptions
	LoadStatus(ctx context.Context, containersOnly bool) (dto.ContainerStatus, error)
	PageNetwork(req dto.PageContainerResource) (int64, interface{}, error)
	ListNetwork() ([]dto.Options, error)
	PageVolume(req dto.PageContainerResource) (int64, interface{}, error)
	ListVolume() ([]dto.Options, error)

	PageCompose(req dto.PageCompose) (int64, interface{}, error)
	LoadComposeEnv(name string) (string, error)
	CreateCompose(req dto.ComposeCreate) error
	ComposeOperation(req dto.ComposeOperation) error
	TestCompose(req dto.ComposeCreate) (bool, error)
	ComposeUpdate(req dto.ComposeUpdate) error
	ComposePin(req dto.ComposePin) error
	ComposeGroup(req dto.ComposeGroup) error
	ComposeLogClean(req dto.ComposeLogClean) error

	ContainerCreate(req dto.ContainerOperate, inThread bool) error
	ContainerUpdate(req dto.ContainerOperate) error
	ContainerUpgrade(req dto.ContainerUpgrade) error
	ContainerInfo(req dto.OperationWithName) (*dto.ContainerOperate, error)
	ContainerListStats(ctx context.Context, ids []string) ([]dto.ContainerListStats, error)
	ContainerItemStats(ctx context.Context, req dto.OperationWithName) (dto.ContainerItemStats, error)
	LoadResourceLimit() (*dto.ResourceLimit, error)
	ContainerRename(req dto.ContainerRename) error
	ContainerCommit(req dto.ContainerCommit) error
	ContainerLogClean(req dto.OperationWithName) error
	ContainerOperation(req dto.ContainerOperation) error
	DownloadContainerLogs(containerType, container, since, tail string, timestamp bool, c *gin.Context) error
	ContainerStats(id string) (*dto.ContainerStats, error)

	Inspect(req dto.InspectReq) (string, error)
	DeleteNetwork(req dto.BatchDelete) error
	CreateNetwork(req dto.NetworkCreate) error
	DeleteVolume(req dto.BatchDelete) error
	CreateVolume(req dto.VolumeCreate) error
	Prune(req dto.ContainerPrune) error

	LoadUsers(req dto.OperationWithName) []string
	ListContainerFiles(req dto.ContainerFileReq) ([]dto.ContainerFileInfo, error)
	UploadContainerFile(req dto.ContainerFileReq, fileName string, fileSize int64, file io.Reader) error
	GetContainerFileContent(req dto.ContainerFileReq) (*dto.ContainerFileContent, error)
	GetContainerFileSize(req dto.ContainerFileReq) (int64, error)
	DeleteContainerFile(req dto.ContainerFileBatchDeleteReq) error
	DownloadContainerFile(ctx context.Context, req dto.ContainerFileReq) (io.ReadCloser, string, string, error)

	StreamLogs(ctx *gin.Context, params dto.StreamLog)
}

func NewIContainerService() IContainerService {
	return &ContainerService{}
}

func (u *ContainerService) Page(ctx context.Context, req dto.PageContainer) (int64, interface{}, error) {
	client, err := docker.NewDockerClient()
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = client.Close() }()
	options := container.ListOptions{All: true}
	if len(req.Filters) != 0 {
		options.Filters = filters.NewArgs()
		options.Filters.Add("label", req.Filters)
	}
	containers, err := client.ContainerList(ctx, options)
	if err != nil {
		return 0, nil, err
	}
	records := searchWithFilter(req, containers)

	// 镜像列优先显示缓存中的来源名称，按该列排序时须在分页前补全。
	if req.OrderBy == "imageName" {
		if err := loadContainerImageChecks(ctx, records); err != nil {
			return 0, nil, err
		}
	}
	sortContainerRecords(records, req)
	total, start, end := len(records), (req.Page-1)*req.PageSize, req.Page*req.PageSize
	backData := records[min(start, total):min(end, total)]
	if req.OrderBy != "imageName" {
		if err := loadContainerImageChecks(ctx, backData); err != nil {
			return 0, nil, err
		}
	}
	for i := 0; i < len(backData); i++ {
		install, _ := appInstallRepo.GetFirst(appInstallRepo.WithContainerName(backData[i].Name))
		if install.ID > 0 {
			backData[i].AppInstallName = install.Name
			backData[i].AppName = install.App.Name
			websites, _ := websiteRepo.GetBy(websiteRepo.WithAppInstallId(install.ID))
			for _, website := range websites {
				backData[i].Websites = append(backData[i].Websites, website.PrimaryDomain)
			}
		}
	}

	return int64(total), backData, nil
}

func loadContainerImageChecks(ctx context.Context, records []dto.ContainerInfo) error {
	// 仅分批读取本地检查结果，避免全量排序时超过数据库参数上限。
	for batch := range slices.Chunk(records, 500) {
		ids := make([]string, 0, len(batch))
		for _, row := range batch {
			ids = append(ids, row.ContainerID)
		}
		var checks []model.ContainerImageCheckUpdate
		if err := global.DB.WithContext(ctx).Where("container_id IN ?", ids).Find(&checks).Error; err != nil {
			return err
		}
		byID := make(map[string]model.ContainerImageCheckUpdate, len(checks))
		for _, check := range checks {
			byID[check.ContainerID] = check
		}
		for i := range batch {
			row := &batch[i]
			check, ok := byID[row.ContainerID]
			if !ok || !sameContainerImage(check.ImageID, row.ImageId) {
				continue
			}
			if check.ImageName != row.ImageName {
				repository, tag, supported := dockerhub.Reference(check.ImageName)
				if !supported || !sameContainerImage(row.ImageName, row.ImageId) {
					continue
				}
				row.SourceImage = "docker.io/" + repository + ":" + tag
			}
			row.CheckStatus = check.CheckStatus
			if check.CheckStatus != "failed" {
				row.LatestVersion = check.LatestVersion
				row.TargetImage = check.TargetImage
				row.HasUpdate = check.HasUpdate
			}
		}
	}
	return nil
}

func (u *ContainerService) List() []dto.ContainerOptions {
	var options []dto.ContainerOptions
	client, err := docker.NewDockerClient()
	if err != nil {
		global.LOG.Errorf("load docker client for contianer list failed, err: %v", err)
		return nil
	}
	defer client.Close()
	containers, err := client.ContainerList(context.Background(), container.ListOptions{All: true})
	if err != nil {
		global.LOG.Errorf("load container list failed, err: %v", err)
		return nil
	}
	for _, container := range containers {
		for _, name := range container.Names {
			if len(name) != 0 {
				options = append(options, dto.ContainerOptions{Name: strings.TrimPrefix(name, "/"), State: container.State})
			}
		}
	}

	return options
}

func (u *ContainerService) ListByImage(imageName string) []dto.ContainerOptions {
	var options []dto.ContainerOptions
	client, err := docker.NewDockerClient()
	if err != nil {
		global.LOG.Errorf("load docker client for contianer list failed, err: %v", err)
		return nil
	}
	defer client.Close()
	containers, err := client.ContainerList(context.Background(), container.ListOptions{All: true})
	if err != nil {
		global.LOG.Errorf("load container list failed, err: %v", err)
		return nil
	}
	for _, container := range containers {
		if container.Image != imageName {
			continue
		}
		for _, name := range container.Names {
			if len(name) != 0 {
				options = append(options, dto.ContainerOptions{Name: strings.TrimPrefix(name, "/"), State: container.State})
			}
		}
	}

	return options
}

func (u *ContainerService) LoadStatus(ctx context.Context, containersOnly bool) (dto.ContainerStatus, error) {
	var data dto.ContainerStatus
	client, err := docker.NewDockerClient()
	if err != nil {
		return data, err
	}
	defer client.Close()
	if !containersOnly {
		images, _ := client.ImageList(ctx, image.ListOptions{All: true})
		data.ImageCount = len(images)
		repo, _ := imageRepoRepo.List()
		data.RepoCount = len(repo)
		templates, _ := composeRepo.List()
		data.ComposeTemplateCount = len(templates)
		networks, _ := client.NetworkList(ctx, network.ListOptions{})
		data.NetworkCount = len(networks)
		volumes, _ := client.VolumeList(ctx, volume.ListOptions{})
		data.VolumeCount = len(volumes.Volumes)
		data.ComposeCount = loadComposeCount(client)
	}
	containers, err := client.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return data, err
	}
	data.ContainerCount = len(containers)
	for _, item := range containers {
		switch item.State {
		case "created":
			data.Created++
		case "running":
			data.Running++
		case "paused":
			data.Paused++
		case "restarting":
			data.Restarting++
		case "dead":
			data.Dead++
		case "exited":
			data.Exited++
		case "removing":
			data.Removing++
		}
	}
	return data, nil
}
func (u *ContainerService) ContainerItemStats(ctx context.Context, req dto.OperationWithName) (dto.ContainerItemStats, error) {
	var data dto.ContainerItemStats
	client, err := docker.NewDockerClient()
	if err != nil {
		return data, err
	}
	defer client.Close()
	if req.Name != "system" {
		containerInfo, _, err := client.ContainerInspectWithRaw(ctx, req.Name, true)
		if err != nil {
			return data, err
		}
		data.SizeRw = *containerInfo.SizeRw
		data.SizeRootFs = *containerInfo.SizeRootFs
		return data, nil
	}

	usage, err := client.DiskUsage(ctx, types.DiskUsageOptions{})
	if err != nil {
		return data, err
	}
	for _, item := range usage.Images {
		data.ImageUsage += item.Size
		if item.Containers < 1 {
			data.ImageReclaimable += item.Size
		}
	}
	for _, item := range usage.Containers {
		data.ContainerUsage += item.SizeRw
		if item.State != "running" {
			data.ContainerReclaimable += item.SizeRw
		}
	}
	for _, item := range usage.Volumes {
		data.VolumeUsage += item.UsageData.Size
		if item.UsageData.RefCount == 0 {
			data.VolumeReclaimable += item.UsageData.Size
		}
	}
	for _, item := range usage.BuildCache {
		data.BuildCacheUsage += item.Size
	}
	return data, nil
}
func (u *ContainerService) ContainerListStats(ctx context.Context, ids []string) ([]dto.ContainerListStats, error) {
	client, err := docker.NewDockerClient()
	if err != nil {
		return nil, err
	}
	defer client.Close()
	options := container.ListOptions{All: true}
	if ids != nil {
		if len(ids) == 0 {
			return []dto.ContainerListStats{}, nil
		}
		options.Filters = filters.NewArgs()
		for _, id := range ids {
			options.Filters.Add("id", id)
		}
	}
	list, err := client.ContainerList(ctx, options)
	if err != nil {
		return nil, err
	}
	return collectContainerListStats(ctx, client, list), nil
}

func (u *ContainerService) Inspect(req dto.InspectReq) (string, error) {
	client, err := docker.NewDockerClient()
	if err != nil {
		return "", err
	}
	defer client.Close()
	var inspectInfo interface{}
	switch req.Type {
	case "container":
		inspectInfo, err = client.ContainerInspect(context.Background(), req.ID)
	case "compose":
		config, workdir := "", ""
		options := container.ListOptions{All: true}
		options.Filters = filters.NewArgs()
		options.Filters.Add("label", fmt.Sprintf("%s=%s", composeProjectLabel, req.ID))
		containers, err := client.ContainerList(context.Background(), options)
		if err != nil {
			return "", err
		}
		if len(containers) == 0 {
			composeItem, err := composeRepo.GetRecord(repo.WithByName(req.ID))
			if err != nil {
				return "", err
			}
			config = composeItem.Path
			workdir = filepath.Dir(primaryComposePath(config))
		} else {
			config = containers[0].Labels[composeConfigLabel]
			workdir = containers[0].Labels[composeWorkdirLabel]
		}
		composeFiles, err := resolveComposeFiles(workdir, config)
		if err != nil {
			return "", err
		}
		filePath := composeFiles[0]
		if strings.TrimSpace(req.Detail) != "" {
			selectedFiles, err := resolveComposeFiles(workdir, req.Detail)
			if err != nil {
				return "", err
			}
			if len(selectedFiles) != 1 || !slices.Contains(composeFiles, selectedFiles[0]) {
				return "", fmt.Errorf("compose file %s does not belong to project %s", req.Detail, req.ID)
			}
			filePath = selectedFiles[0]
		}
		info, err := os.Stat(filePath)
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("compose path %s is not a regular file", filePath)
		}
		content, err := os.ReadFile(filePath)
		if err != nil {
			return "", err
		}
		return string(content), nil
	case "image":
		inspectInfo, _, err = client.ImageInspectWithRaw(context.Background(), req.ID)
	case "network":
		inspectInfo, err = client.NetworkInspect(context.TODO(), req.ID, network.InspectOptions{})
	case "volume":
		inspectInfo, err = client.VolumeInspect(context.TODO(), req.ID)
	}
	if err != nil {
		return "", err
	}
	bytes, err := json.Marshal(inspectInfo)
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}

func (u *ContainerService) Prune(req dto.ContainerPrune) error {
	name := ""
	switch req.PruneType {
	case "container":
		name = "Container"
	case "image":
		name = "Image"
	case "volume":
		name = "Volume"
	case "buildcache":
		name = "BuildCache"
	case "network":
		name = "Network"
	}
	taskItem, err := task.NewTaskWithOps(i18n.GetMsgByKey(name), task.TaskClean, task.TaskScopeContainer, req.TaskID, 1)
	if err != nil {
		global.LOG.Errorf("new task for create container failed, err: %v", err)
		return err
	}

	taskItem.AddSubTask(i18n.GetMsgByKey("TaskClean"), func(t *task.Task) error {
		if err := t.TaskCtx.Err(); err != nil {
			return err
		}
		client, err := docker.NewDockerClient()
		if err != nil {
			return err
		}
		defer client.Close()
		pruneFilters := filters.NewArgs()
		if req.WithTagAll {
			pruneFilters.Add("dangling", "false")
			if req.PruneType != "image" {
				pruneFilters.Add("until", "24h")
			}
		}
		taskItem.Log(i18n.GetMsgByKey("PruneStart"))
		SpaceReclaimed := 0
		switch req.PruneType {
		case "container":
			rep, err := client.ContainersPrune(context.Background(), pruneFilters)
			if err != nil {
				return err
			}
			SpaceReclaimed = int(rep.SpaceReclaimed)
		case "image":
			rep, err := client.ImagesPrune(context.Background(), pruneFilters)
			if err != nil {
				return err
			}
			SpaceReclaimed = int(rep.SpaceReclaimed)
		case "network":
			return cleanUnusedNetworks(t, client)
		case "volume":
			versions, err := client.ServerVersion(context.Background())
			if err != nil {
				return err
			}
			if common.ComparePanelVersion(versions.APIVersion, "1.42") {
				pruneFilters.Add("all", "true")
			}
			rep, err := client.VolumesPrune(context.Background(), pruneFilters)
			if err != nil {
				return err
			}
			SpaceReclaimed = int(rep.SpaceReclaimed)
		case "buildcache":
			opts := build.CachePruneOptions{}
			opts.All = true
			rep, err := client.BuildCachePrune(context.Background(), opts)
			if err != nil {
				return err
			}
			SpaceReclaimed = int(rep.SpaceReclaimed)
		}
		taskItem.Log(i18n.GetMsgWithMap("PruneHelper", map[string]interface{}{"name": i18n.GetMsgByKey(name), "size": common.LoadSizeUnit2F(float64(SpaceReclaimed))}))
		return nil
	}, nil)
	go func() {
		_ = taskItem.Execute()
	}()
	return nil
}

func (u *ContainerService) LoadResourceLimit() (*dto.ResourceLimit, error) {
	cpuCounts, err := cpu.Counts(true)
	if err != nil {
		return nil, fmt.Errorf("load cpu limit failed, err: %v", err)
	}
	memoryInfo, err := mem.VirtualMemory()
	if err != nil {
		return nil, fmt.Errorf("load memory limit failed, err: %v", err)
	}

	data := dto.ResourceLimit{
		CPU:    cpuCounts,
		Memory: memoryInfo.Total,
	}
	return &data, nil
}

func (u *ContainerService) ContainerCreate(req dto.ContainerOperate, inThread bool) error {
	client, err := docker.NewDockerClient()
	if err != nil {
		return err
	}
	unlock := containerOperationLock.lock(req.Name)
	ctx := context.Background()
	newContainer, _ := client.ContainerInspect(ctx, req.Name)
	if newContainer.ContainerJSONBase != nil {
		unlock()
		_ = client.Close()
		return buserr.New("ErrContainerName")
	}

	taskItem, err := task.NewTaskWithOps(req.Name, task.TaskCreate, task.TaskScopeContainer, req.TaskID, 1)
	if err != nil {
		unlock()
		_ = client.Close()
		global.LOG.Errorf("new task for create container failed, err: %v", err)
		return err
	}

	taskItem.AddSubTask(i18n.GetWithName("ContainerImagePull", req.Image), func(t *task.Task) error {
		if !checkImageExist(client, req.Image) || req.ForcePull {
			if err := pullImages(taskItem, client, req.Image); err != nil {
				if !req.ForcePull {
					return err
				}
			}
		}
		return nil
	}, nil)

	taskItem.AddSubTask(i18n.GetMsgByKey("ContainerImageCheck"), func(t *task.Task) error {
		imageInfo, _, err := client.ImageInspectWithRaw(ctx, req.Image)
		if err != nil {
			return err
		}
		if len(req.Entrypoint) == 0 {
			req.Entrypoint = imageInfo.Config.Entrypoint
		}
		if len(req.Cmd) == 0 {
			req.Cmd = imageInfo.Config.Cmd
		}
		return nil
	}, nil)

	taskItem.AddSubTask(i18n.GetWithName("ContainerCreate", req.Name), func(t *task.Task) error {
		config, hostConf, networkConf, err := loadConfigInfo(true, req, nil)
		if err == nil {
			err = applyContainerGPU(hostConf, req.GPU, client.DaemonHost())
		}
		taskItem.LogWithStatus(i18n.GetMsgByKey("ContainerLoadInfo"), err)
		if err != nil {
			return err
		}
		if err := normalizeContainerEndpointSettings(ctx, client, networkConf, nil); err != nil {
			return err
		}
		con, err := client.ContainerCreate(ctx, config, hostConf, networkConf, &v1.Platform{}, req.Name)
		if err != nil {
			taskItem.Log(i18n.GetMsgByKey("ContainerCreateFailed"))
			if con.ID != "" {
				_ = client.ContainerRemove(ctx, con.ID, container.RemoveOptions{RemoveVolumes: true, Force: true})
			}
			return err
		}
		err = client.ContainerStart(ctx, con.ID, container.StartOptions{})
		taskItem.LogWithStatus(i18n.GetMsgByKey("ContainerStartCheck"), err)
		if err != nil {
			taskItem.Log(i18n.GetMsgByKey("ContainerCreateFailed"))
			_ = client.ContainerRemove(ctx, con.ID, container.RemoveOptions{RemoveVolumes: true, Force: true})
			return fmt.Errorf("create successful but start failed, err: %v", err)
		}
		return nil
	}, nil)

	if inThread {
		go func() {
			defer unlock()
			defer client.Close()
			if err := taskItem.Execute(); err != nil {
				global.LOG.Error(err.Error())
			}
		}()
		return nil
	}
	defer unlock()
	defer client.Close()
	return taskItem.Execute()
}

func (u *ContainerService) ContainerInfo(req dto.OperationWithName) (*dto.ContainerOperate, error) {
	client, err := docker.NewDockerClient()
	if err != nil {
		return nil, err
	}
	defer client.Close()
	ctx := context.Background()
	oldContainer, err := client.ContainerInspect(ctx, req.Name)
	if err != nil {
		return nil, err
	}

	var data dto.ContainerOperate
	data.Name = strings.ReplaceAll(oldContainer.Name, "/", "")
	data.Image = oldContainer.Config.Image
	if oldContainer.NetworkSettings != nil {
		for net, val := range oldContainer.NetworkSettings.Networks {
			data.Networks = append(data.Networks, loadContainerNetworkInfo(net, val))
		}
	}

	exposePorts, _ := loadPortByInspect(oldContainer.ID, client)
	data.ExposedPorts = loadContainerPortForInfo(exposePorts)
	data.Hostname = oldContainer.Config.Hostname
	data.DNS = oldContainer.HostConfig.DNS
	for _, item := range oldContainer.HostConfig.ExtraHosts {
		parts := strings.SplitN(item, ":", 2)
		if len(parts) != 2 || len(parts[0]) == 0 || len(parts[1]) == 0 {
			continue
		}
		data.ExtraHosts = append(data.ExtraHosts, dto.ExtraHost{
			Hostname: parts[0],
			IP:       parts[1],
		})
	}
	data.DomainName = oldContainer.Config.Domainname

	data.Cmd = oldContainer.Config.Cmd
	data.WorkingDir = oldContainer.Config.WorkingDir
	data.User = oldContainer.Config.User
	data.OpenStdin = oldContainer.Config.OpenStdin
	data.Tty = oldContainer.Config.Tty
	data.Entrypoint = oldContainer.Config.Entrypoint
	data.Env = oldContainer.Config.Env
	gpu, _, gpuErr := readContainerGPU(oldContainer.HostConfig.DeviceRequests)
	data.GPU, data.GPUReadOnly = gpu, gpuErr != nil
	data.CPUShares = oldContainer.HostConfig.CPUShares
	data.BlkioWeight = &oldContainer.HostConfig.BlkioWeight
	for key, val := range oldContainer.Config.Labels {
		data.Labels = append(data.Labels, fmt.Sprintf("%s=%s", key, val))
	}
	data.AutoRemove = oldContainer.HostConfig.AutoRemove
	data.Privileged = oldContainer.HostConfig.Privileged
	data.PublishAllPorts = oldContainer.HostConfig.PublishAllPorts
	data.RestartPolicy = string(oldContainer.HostConfig.RestartPolicy.Name)
	if oldContainer.HostConfig.NanoCPUs != 0 {
		data.NanoCPUs = float64(oldContainer.HostConfig.NanoCPUs) / 1000000000
	}
	if oldContainer.HostConfig.Memory != 0 {
		data.Memory = float64(oldContainer.HostConfig.Memory) / 1024 / 1024
	}
	data.Volumes = loadVolumeBinds(oldContainer.Mounts)

	return &data, nil
}

func loadContainerNetworkInfo(name string, endpoint *network.EndpointSettings) dto.ContainerNetwork {
	item := dto.ContainerNetwork{Network: name}
	if endpoint == nil {
		return item
	}
	item.MacAddr = endpoint.MacAddress
	item.Links = append([]string(nil), endpoint.Links...)
	item.Aliases = append([]string(nil), endpoint.Aliases...)
	item.DriverOpts = cloneStringMap(endpoint.DriverOpts)
	item.GwPriority = endpoint.GwPriority
	if endpoint.IPAMConfig != nil {
		item.LinkLocalIPs = append([]string(nil), endpoint.IPAMConfig.LinkLocalIPs...)
	}
	if name != "bridge" && endpoint.IPAMConfig != nil {
		item.Ipv4 = endpoint.IPAMConfig.IPv4Address
		item.Ipv6 = endpoint.IPAMConfig.IPv6Address
	}
	return item
}

func cloneStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return nil
	}
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func (u *ContainerService) ContainerRename(req dto.ContainerRename) error {
	ctx := context.Background()
	client, err := docker.NewDockerClient()
	if err != nil {
		return err
	}
	defer client.Close()
	unlock := containerOperationLock.lock(req.Name, req.NewName)
	defer unlock()

	newContainer, _ := client.ContainerInspect(ctx, req.NewName)
	if newContainer.ContainerJSONBase != nil {
		return buserr.New("ErrContainerName")
	}
	return client.ContainerRename(ctx, req.Name, req.NewName)
}

func (u *ContainerService) ContainerCommit(req dto.ContainerCommit) error {
	ctx := context.Background()
	client, err := docker.NewDockerClient()
	if err != nil {
		return err
	}
	defer client.Close()
	options := container.CommitOptions{
		Reference: req.NewImageName,
		Comment:   req.Comment,
		Author:    req.Author,
		Changes:   nil,
		Pause:     req.Pause,
		Config:    nil,
	}

	taskItem, err := task.NewTaskWithOps(req.NewImageName, task.TaskCommit, task.TaskScopeContainer, req.TaskID, 1)
	if err != nil {
		return fmt.Errorf("new task for container commit failed, err: %v", err)
	}

	go func() {
		taskItem.AddSubTask(i18n.GetWithName("TaskCommit", req.NewImageName), func(t *task.Task) error {
			res, err := client.ContainerCommit(ctx, req.ContainerId, options)
			if err != nil {
				return fmt.Errorf("failed to commit container, err: %v", err)
			}
			taskItem.Log(res.ID)
			return nil
		}, nil)
		_ = taskItem.Execute()
	}()
	return nil
}

func (u *ContainerService) ContainerOperation(req dto.ContainerOperation) error {
	ctx := context.Background()
	client, err := docker.NewDockerClient()
	if err != nil {
		return err
	}
	taskItem, err := task.NewTaskWithOps(strings.Join(req.Names, " "), req.Operation, task.TaskScopeContainer, req.TaskID, 1)
	if err != nil {
		_ = client.Close()
		return fmt.Errorf("new task for container commit failed, err: %v", err)
	}

	for _, item := range req.Names {
		item := item
		taskItem.AddSubTask(item, func(t *task.Task) error {
			unlock := containerOperationLock.lock(item)
			defer unlock()
			var operationErr error
			switch req.Operation {
			case constant.ContainerOpStart:
				operationErr = client.ContainerStart(ctx, item, container.StartOptions{})
			case constant.ContainerOpStop:
				operationErr = client.ContainerStop(ctx, item, container.StopOptions{})
			case constant.ContainerOpRestart:
				operationErr = client.ContainerRestart(ctx, item, container.StopOptions{})
			case constant.ContainerOpKill:
				operationErr = client.ContainerKill(ctx, item, "SIGKILL")
			case constant.ContainerOpPause:
				operationErr = client.ContainerPause(ctx, item)
			case constant.ContainerOpUnpause:
				operationErr = client.ContainerUnpause(ctx, item)
			case constant.ContainerOpRemove:
				operationErr = client.ContainerRemove(ctx, item, container.RemoveOptions{RemoveVolumes: true, Force: true})
			}
			return operationErr
		}, nil)
	}

	go func() {
		defer client.Close()
		_ = taskItem.Execute()
	}()
	return nil
}

func (u *ContainerService) ContainerLogClean(req dto.OperationWithName) error {
	client, err := docker.NewDockerClient()
	if err != nil {
		return err
	}
	defer client.Close()
	unlock := containerOperationLock.lock(req.Name)
	defer unlock()
	ctx := context.Background()
	containerItem, err := client.ContainerInspect(ctx, req.Name)
	if err != nil {
		return err
	}
	if err := client.ContainerStop(ctx, containerItem.ID, container.StopOptions{}); err != nil {
		return err
	}
	file, err := os.OpenFile(containerItem.LogPath, os.O_RDWR|os.O_CREATE, constant.FilePerm)
	if err != nil {
		return err
	}
	defer file.Close()
	if err = file.Truncate(0); err != nil {
		return err
	}
	_, _ = file.Seek(0, 0)

	files, _ := filepath.Glob(fmt.Sprintf("%s.*", containerItem.LogPath))
	for _, file := range files {
		_ = os.Remove(file)
	}

	if err := client.ContainerStart(ctx, containerItem.ID, container.StartOptions{}); err != nil {
		return err
	}
	return nil
}

func (u *ContainerService) StreamLogs(ctx *gin.Context, params dto.StreamLog) {
	// Establish the stream even when the container has no output yet.
	_, _ = io.WriteString(ctx.Writer, ": connected\n\n")
	ctx.Writer.Flush()
	messageChan := make(chan string, 1024)
	errorChan := make(chan error, 1)
	logCtx, cancel := context.WithCancel(ctx.Request.Context())
	defer cancel()
	doneChan := logCtx.Done()
	go collectLogs(doneChan, params, messageChan, errorChan)
	ctx.Stream(func(w io.Writer) bool {
		return writeContainerLogMessage(w, doneChan, messageChan, errorChan)
	})
}

func writeContainerLogMessage(w io.Writer, done <-chan struct{}, messages <-chan string, errors <-chan error) bool {
	select {
	case <-done:
		return false
	case message, ok := <-messages:
		if ok {
			_, err := fmt.Fprintf(w, "data: %s\n\n", base64.StdEncoding.EncodeToString([]byte(message)))
			return err == nil
		}
		// The collector closes both channels when it finishes. Drain all buffered
		// logs before handling its result, or a ready error channel can drop the tail.
		if err := <-errors; err != nil {
			if err == errLogContainerMissing {
				_, _ = fmt.Fprint(w, "event: container-missing\ndata: {}\n\n")
				return false
			}
			_, _ = fmt.Fprintf(w, "event: error\ndata: %v\n\n", err)
		} else {
			_, _ = io.WriteString(w, "event: complete\ndata: {}\n\n")
		}
		return false
	}
}

func collectLogs(done <-chan struct{}, params dto.StreamLog, messageChan chan<- string, errorChan chan<- error) {
	defer close(messageChan)
	defer close(errorChan)
	if err := checkLogContainers(params); err != nil {
		errorChan <- err
		return
	}
	var cmdArgs []string
	cmdArgs = append(cmdArgs, "logs")
	if params.Follow {
		cmdArgs = append(cmdArgs, "-f")
	}
	if params.Timestamp {
		cmdArgs = append(cmdArgs, "-t")
	}
	if params.Tail != "0" {
		cmdArgs = append(cmdArgs, "--tail", params.Tail)
	}
	if params.Since != "all" {
		cmdArgs = append(cmdArgs, "--since", params.Since)
	}
	if params.Container != "" {
		cmdArgs = append(cmdArgs, params.Container)
	}

	var dockerCmd *exec.Cmd
	if params.Type == "compose" {
		dockerComposeCmd := common.GetDockerComposeCommand()
		var yamlFiles []string
		for _, item := range strings.Split(params.Compose, ",") {
			if len(item) != 0 {
				yamlFiles = append(yamlFiles, "-f", item)
			}
		}
		if dockerComposeCmd == "docker-compose" {
			newCmdArgs := append(yamlFiles, cmdArgs...)
			dockerCmd = exec.Command(dockerComposeCmd, newCmdArgs...)
		} else {
			newCmdArgs := append(append([]string{"compose"}, yamlFiles...), cmdArgs...)
			dockerCmd = exec.Command("docker", newCmdArgs...)
		}
	} else {
		dockerCmd = exec.Command("docker", cmdArgs...)
	}

	dockerCmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdout, err := dockerCmd.StdoutPipe()
	if err != nil {
		errorChan <- fmt.Errorf("failed to get stdout pipe: %v", err)
		return
	}

	dockerCmd.Stderr = dockerCmd.Stdout

	if err = dockerCmd.Start(); err != nil {
		errorChan <- fmt.Errorf("failed to start docker logs command: %v", err)
		return
	}

	defer func() {
		if dockerCmd.Process != nil {
			if pgid, err := syscall.Getpgid(dockerCmd.Process.Pid); err == nil {
				_ = syscall.Kill(-pgid, syscall.SIGKILL)
			}
			_ = dockerCmd.Process.Kill()
			_ = dockerCmd.Wait()
		}
	}()

	processKilled := false
	go func() {
		<-done
		if !processKilled && dockerCmd.Process != nil {
			processKilled = true
			if pgid, err := syscall.Getpgid(dockerCmd.Process.Pid); err == nil {
				_ = syscall.Kill(-pgid, syscall.SIGKILL)
			}
			_ = dockerCmd.Process.Kill()
		}
	}()

	buffer := make([]byte, 32*1024)
	for {
		n, err := stdout.Read(buffer)
		if n > 0 {
			select {
			case messageChan <- string(buffer[:n]):
			case <-done:
				return
			}
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			errorChan <- fmt.Errorf("reader error: %v", err)
			return
		}
	}
	if err := dockerCmd.Wait(); err != nil {
		errorChan <- err
	}
}

func (u *ContainerService) DownloadContainerLogs(containerType, container, since, tail string, timestamp bool, c *gin.Context) error {
	if cmd.CheckIllegal(container, since, tail) {
		return buserr.New("ErrCmdIllegal")
	}
	ctx := c.Request.Context()
	commandArg := []string{"logs", container}
	dockerCommand := global.CONF.DockerConfig.Command
	if containerType == "compose" {
		var yamlFiles []string
		for _, item := range strings.Split(container, ",") {
			if len(item) != 0 {
				yamlFiles = append(yamlFiles, "-f", item)
			}
		}
		if dockerCommand == "docker-compose" {
			commandArg = append(yamlFiles, "logs")
		} else {
			commandArg = append(append([]string{"compose"}, yamlFiles...), "logs")
		}
	}

	if tail != "0" {
		commandArg = append(commandArg, "--tail")
		commandArg = append(commandArg, tail)
	}
	if since != "all" {
		commandArg = append(commandArg, "--since")
		commandArg = append(commandArg, since)
	}
	if timestamp {
		commandArg = append(commandArg, "-t")
	}
	var dockerCmd *exec.Cmd
	if containerType == "compose" && dockerCommand == "docker-compose" {
		dockerCmd = exec.CommandContext(ctx, "docker-compose", commandArg...)
	} else {
		dockerCmd = exec.CommandContext(ctx, "docker", commandArg...)
	}
	dockerCmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := dockerCmd.StdoutPipe()
	if err != nil {
		return err
	}
	dockerCmd.Stderr = dockerCmd.Stdout
	if err := dockerCmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			killContainerLogProcess(dockerCmd)
		case <-done:
		}
	}()
	defer close(done)

	tempFile, err := os.CreateTemp("", "cmd_output_*.txt")
	if err != nil {
		killContainerLogProcess(dockerCmd)
		_ = dockerCmd.Wait()
		return err
	}
	defer tempFile.Close()
	defer func() {
		if err := os.Remove(tempFile.Name()); err != nil {
			global.LOG.Errorf("os.Remove() failed: %v", err)
		}
	}()
	if copyErr := copyContainerLogOutput(tempFile, stdout); copyErr != nil {
		killContainerLogProcess(dockerCmd)
		_ = dockerCmd.Wait()
		return copyErr
	}
	if waitErr := dockerCmd.Wait(); waitErr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return waitErr
	}
	if _, err := tempFile.Seek(0, io.SeekStart); err != nil {
		return err
	}
	info, err := tempFile.Stat()
	if err != nil {
		return err
	}

	c.Header("Content-Length", strconv.FormatInt(info.Size(), 10))
	c.Header("Content-Disposition", "attachment; filename*=utf-8''"+url.PathEscape(info.Name()))
	http.ServeContent(c.Writer, c.Request, info.Name(), info.ModTime(), tempFile)
	return nil
}

func copyContainerLogOutput(dst io.Writer, src io.Reader) error {
	reader := bufio.NewReader(src)
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			cleanLine := containerLogAnsiRegex.ReplaceAllString(line, "")
			if _, writeErr := io.WriteString(dst, cleanLine); writeErr != nil {
				return writeErr
			}
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func killContainerLogProcess(command *exec.Cmd) {
	if command == nil || command.Process == nil {
		return
	}
	if pgid, err := syscall.Getpgid(command.Process.Pid); err == nil {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		return
	}
	_ = command.Process.Kill()
}

func (u *ContainerService) ContainerStats(id string) (*dto.ContainerStats, error) {
	client, err := docker.NewDockerClient()
	if err != nil {
		return nil, err
	}
	defer client.Close()
	res, err := client.ContainerStats(context.TODO(), id, false)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	var stats *container.StatsResponse
	if err := json.Unmarshal(body, &stats); err != nil {
		return nil, err
	}
	var data dto.ContainerStats
	data.CPUPercent = calculateCPUPercentUnix(stats)
	data.IORead, data.IOWrite = calculateBlockIO(stats.BlkioStats)
	data.Memory = float64(stats.MemoryStats.Usage) / 1024 / 1024
	if cache, ok := stats.MemoryStats.Stats["cache"]; ok {
		data.Cache = float64(cache) / 1024 / 1024
	}
	data.NetworkRX, data.NetworkTX = calculateNetwork(stats.Networks)
	data.ShotTime = stats.Read
	return &data, nil
}

func (u *ContainerService) LoadUsers(req dto.OperationWithName) []string {
	var users []string
	std, err := cmd.RunDockerExecWithStdout(20*time.Second, req.Name, "cat", "/etc/passwd")
	if err != nil {
		return users
	}
	lines := strings.Split(string(std), "\n")
	for _, line := range lines {
		if strings.Contains(line, ":") {
			users = append(users, strings.Split(line, ":")[0])
		}
	}
	return users
}

func (u *ContainerService) ListContainerFiles(req dto.ContainerFileReq) ([]dto.ContainerFileInfo, error) {
	if len(req.Path) == 0 {
		req.Path = "/"
	}
	cli, err := docker.NewDockerClient()
	if err != nil {
		return nil, err
	}
	defer cli.Close()

	ctx := context.Background()
	stat, err := cli.ContainerStatPath(ctx, req.ContainerID, req.Path)
	if err != nil {
		return nil, normalizeContainerFileError(err)
	}
	isDir := stat.Mode.IsDir()
	isLink := stat.Mode&os.ModeSymlink != 0
	if isLink && !isDir {
		linkDir, linkErr := isContainerDir(cli, req.ContainerID, req.Path)
		if linkErr == nil {
			isDir = linkDir
		}
	}
	if !isDir {
		return []dto.ContainerFileInfo{toContainerFileInfo(req.Path, stat, isDir)}, nil
	}

	output, err := runContainerCommand(cli, req.ContainerID, []string{"ls", "-1A", "--", req.Path})
	if err != nil {
		return nil, normalizeContainerFileError(err)
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	files := make([]dto.ContainerFileInfo, 0, len(lines))
	for _, line := range lines {
		name := strings.TrimSpace(line)
		if len(name) == 0 || name == "." || name == ".." {
			continue
		}
		childPath := req.Path
		if childPath == "/" {
			childPath = "/" + name
		} else {
			childPath = strings.TrimSuffix(childPath, "/") + "/" + name
		}
		childStat, statErr := cli.ContainerStatPath(ctx, req.ContainerID, childPath)
		if statErr != nil {
			continue
		}
		childIsDir := childStat.Mode.IsDir()
		if childStat.Mode&os.ModeSymlink != 0 && !childIsDir {
			linkDir, linkErr := isContainerDir(cli, req.ContainerID, childPath)
			if linkErr == nil {
				childIsDir = linkDir
			}
		}
		files = append(files, toContainerFileInfo(childPath, childStat, childIsDir))
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].IsDir != files[j].IsDir {
			return files[i].IsDir
		}
		return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name)
	})
	return files, nil
}

func (u *ContainerService) DeleteContainerFile(req dto.ContainerFileBatchDeleteReq) error {
	for _, item := range req.Paths {
		if strings.TrimSpace(item) == "/" {
			return buserr.New("ErrPathNotDelete")
		}
	}
	cli, err := docker.NewDockerClient()
	if err != nil {
		return err
	}
	defer cli.Close()

	command := []string{"rm", "-rf", "--"}
	command = append(command, req.Paths...)
	_, err = runContainerCommand(cli, req.ContainerID, command)
	return err
}

func (u *ContainerService) UploadContainerFile(req dto.ContainerFileReq, fileName string, fileSize int64, file io.Reader) error {
	if len(req.Path) == 0 {
		req.Path = "/"
	}
	safeName := path.Base(fileName)
	if safeName == "." || safeName == "/" || len(safeName) == 0 {
		return buserr.New("ErrInvalidChar")
	}

	cli, err := docker.NewDockerClient()
	if err != nil {
		return err
	}
	defer cli.Close()

	ctx := context.Background()
	stat, err := cli.ContainerStatPath(ctx, req.ContainerID, req.Path)
	if err != nil {
		if _, mkErr := runContainerCommand(cli, req.ContainerID, []string{"mkdir", "-p", "--", req.Path}); mkErr != nil {
			return mkErr
		}
		stat, err = cli.ContainerStatPath(ctx, req.ContainerID, req.Path)
		if err != nil {
			return err
		}
	}
	if !stat.Mode.IsDir() {
		return fmt.Errorf("path %s is not directory", req.Path)
	}

	pipeReader, pipeWriter := io.Pipe()
	writeErr := make(chan error, 1)
	go func() {
		tw := tar.NewWriter(pipeWriter)
		header := &tar.Header{
			Name:    safeName,
			Mode:    0644,
			Size:    fileSize,
			ModTime: time.Now(),
		}
		if err := tw.WriteHeader(header); err != nil {
			_ = tw.Close()
			_ = pipeWriter.CloseWithError(err)
			writeErr <- err
			return
		}
		if _, err := io.Copy(tw, file); err != nil {
			_ = tw.Close()
			_ = pipeWriter.CloseWithError(err)
			writeErr <- err
			return
		}
		if err := tw.Close(); err != nil {
			_ = pipeWriter.CloseWithError(err)
			writeErr <- err
			return
		}
		_ = pipeWriter.Close()
		writeErr <- nil
	}()

	err = cli.CopyToContainer(ctx, req.ContainerID, req.Path, pipeReader, container.CopyToContainerOptions{
		CopyUIDGID: true,
	})
	if err != nil {
		_ = pipeReader.CloseWithError(err)
		_ = pipeWriter.CloseWithError(err)
		<-writeErr
		return err
	}
	if err := <-writeErr; err != nil {
		return err
	}
	return nil
}

func (u *ContainerService) GetContainerFileContent(req dto.ContainerFileReq) (*dto.ContainerFileContent, error) {
	if len(req.Path) == 0 {
		return nil, buserr.New("ErrInvalidChar")
	}
	cli, err := docker.NewDockerClient()
	if err != nil {
		return nil, err
	}
	defer cli.Close()

	stat, err := cli.ContainerStatPath(context.Background(), req.ContainerID, req.Path)
	if err != nil {
		return nil, normalizeContainerFileError(err)
	}
	if stat.Mode.IsDir() {
		return nil, fmt.Errorf("path %s is directory", req.Path)
	}

	content := &dto.ContainerFileContent{Size: stat.Size}
	headBytes, err := runContainerCommandRaw(cli, req.ContainerID, []string{"head", "-c", "4096", "--", req.Path})
	if err != nil {
		return nil, err
	}
	if bytes.IndexByte(headBytes, 0) >= 0 {
		content.IsBinary = true
		return content, nil
	}

	const inlinePreviewMax = 512 * 1024
	if stat.Size <= inlinePreviewMax {
		raw, err := runContainerCommandRaw(cli, req.ContainerID, []string{"cat", "--", req.Path})
		if err != nil {
			return nil, err
		}
		content.Content = string(raw)
		return content, nil
	}

	raw, err := runContainerCommandRaw(cli, req.ContainerID, []string{"tail", "-n", "300", "--", req.Path})
	if err != nil {
		return nil, err
	}
	content.Content = string(raw)
	content.Truncated = true
	return content, nil
}

func (u *ContainerService) GetContainerFileSize(req dto.ContainerFileReq) (int64, error) {
	if len(req.Path) == 0 {
		return 0, buserr.New("ErrInvalidChar")
	}
	cli, err := docker.NewDockerClient()
	if err != nil {
		return 0, err
	}
	defer cli.Close()

	stat, err := cli.ContainerStatPath(context.Background(), req.ContainerID, req.Path)
	if err != nil {
		return 0, normalizeContainerFileError(err)
	}
	if !stat.Mode.IsDir() {
		return stat.Size, nil
	}
	output, err := runContainerCommand(cli, req.ContainerID, []string{"du", "-sb", "--", req.Path})
	if err != nil {
		return 0, err
	}
	parts := strings.Fields(output)
	if len(parts) == 0 {
		return 0, fmt.Errorf("invalid du output")
	}
	size, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, err
	}
	return size, nil
}

func (u *ContainerService) DownloadContainerFile(ctx context.Context, req dto.ContainerFileReq) (io.ReadCloser, string, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(req.Path) == 0 {
		req.Path = "/"
	}
	cli, err := docker.NewDockerClient()
	if err != nil {
		return nil, "", "", err
	}

	stat, err := cli.ContainerStatPath(ctx, req.ContainerID, req.Path)
	if err != nil {
		_ = cli.Close()
		return nil, "", "", normalizeContainerFileError(err)
	}

	fileName := stat.Name
	if len(fileName) == 0 {
		fileName = "container-file"
	}
	if stat.Mode.IsDir() {
		if _, err := runContainerCommand(cli, req.ContainerID, []string{"tar", "--help"}); err != nil {
			_ = cli.Close()
			return nil, "", "", fmt.Errorf("tar command not found in container")
		}

		targetPath := path.Clean(req.Path)
		parentPath := path.Dir(targetPath)
		targetName := path.Base(targetPath)
		if parentPath == "." || parentPath == "" {
			parentPath = "/"
		}
		tarStream, err := runContainerCommandStream(ctx, cli, req.ContainerID, []string{
			"tar", "-czf", "-", "-C", parentPath, "--", targetName,
		})
		if err != nil {
			_ = cli.Close()
			return nil, "", "", err
		}
		if !strings.HasSuffix(fileName, ".tar.gz") {
			fileName += ".tar.gz"
		}
		return &closeHookReader{
			ReadCloser: tarStream,
			onClose:    cli.Close,
		}, fileName, "application/gzip", nil
	}

	fileStream, err := runContainerCommandStream(ctx, cli, req.ContainerID, []string{"cat", "--", req.Path})
	if err != nil {
		_ = cli.Close()
		return nil, "", "", err
	}
	return &closeHookReader{
		ReadCloser: fileStream,
		onClose:    cli.Close,
	}, fileName, "application/octet-stream", nil
}

func normalizeContainerFileError(err error) error {
	if err == nil {
		return nil
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "no such file or directory") || strings.Contains(message, "not found") {
		return buserr.New("ErrPathNotFound")
	}
	return err
}

func runContainerCommand(cli *client.Client, containerID string, command []string) (string, error) {
	raw, err := runContainerCommandRaw(cli, containerID, command)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

type closeHookReader struct {
	io.ReadCloser
	onClose   func() error
	closeOnce sync.Once
	closeErr  error
}

func (r *closeHookReader) Close() error {
	r.closeOnce.Do(func() {
		if r.ReadCloser != nil {
			r.closeErr = r.ReadCloser.Close()
		}
		if r.onClose != nil {
			if err := r.onClose(); err != nil && r.closeErr == nil {
				r.closeErr = err
			}
		}
	})
	return r.closeErr
}

func runContainerCommandRaw(cli *client.Client, containerID string, command []string) ([]byte, error) {
	ctx := context.Background()
	resp, err := cli.ContainerExecCreate(ctx, containerID, container.ExecOptions{
		Cmd:          command,
		AttachStdout: true,
		AttachStderr: true,
	})
	if err != nil {
		return nil, err
	}
	hijack, err := cli.ContainerExecAttach(ctx, resp.ID, container.ExecAttachOptions{})
	if err != nil {
		return nil, err
	}
	defer hijack.Close()

	raw, err := io.ReadAll(hijack.Reader)
	if err != nil {
		return nil, err
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if _, err := stdcopy.StdCopy(&stdout, &stderr, bytes.NewReader(raw)); err != nil {
		return nil, err
	}
	output := strings.TrimSpace(stdout.String())
	errorOutput := strings.TrimSpace(stderr.String())
	info, err := cli.ContainerExecInspect(ctx, resp.ID)
	if err != nil {
		return nil, err
	}
	if info.ExitCode != 0 {
		if len(errorOutput) != 0 {
			return nil, fmt.Errorf("%s", errorOutput)
		}
		if len(output) == 0 {
			return nil, fmt.Errorf("container command failed with exit code %d", info.ExitCode)
		}
		return nil, fmt.Errorf("%s", output)
	}
	return stdout.Bytes(), nil
}

func runContainerCommandStream(ctx context.Context, cli *client.Client, containerID string, command []string) (io.ReadCloser, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	resp, err := cli.ContainerExecCreate(ctx, containerID, container.ExecOptions{
		Cmd:          command,
		AttachStdout: true,
		AttachStderr: true,
	})
	if err != nil {
		return nil, err
	}
	hijack, err := cli.ContainerExecAttach(ctx, resp.ID, container.ExecAttachOptions{})
	if err != nil {
		return nil, err
	}

	streamCtx, streamCancel := context.WithCancel(ctx)
	pipeReader, pipeWriter := io.Pipe()
	var closeOnce sync.Once
	closeHijack := func() {
		closeOnce.Do(func() {
			hijack.Close()
		})
	}
	// Close the attached stream on cancel so a silent StdCopy read does not block exit.
	stopCancel := context.AfterFunc(streamCtx, func() {
		closeHijack()
		_ = pipeWriter.CloseWithError(streamCtx.Err())
	})
	go func() {
		defer closeHijack()
		defer streamCancel()
		defer stopCancel()
		var stderr bytes.Buffer
		_, copyErr := stdcopy.StdCopy(pipeWriter, &stderr, hijack.Reader)
		if copyErr != nil {
			if streamCtx.Err() != nil {
				_ = pipeWriter.CloseWithError(streamCtx.Err())
				return
			}
			_ = pipeWriter.CloseWithError(copyErr)
			return
		}
		info, inspectErr := cli.ContainerExecInspect(streamCtx, resp.ID)
		if inspectErr != nil {
			_ = pipeWriter.CloseWithError(inspectErr)
			return
		}
		if info.ExitCode != 0 {
			msg := strings.TrimSpace(stderr.String())
			if len(msg) == 0 {
				msg = fmt.Sprintf("container command failed with exit code %d", info.ExitCode)
			}
			_ = pipeWriter.CloseWithError(fmt.Errorf("%s", msg))
			return
		}
		_ = pipeWriter.Close()
	}()
	return &closeHookReader{
		ReadCloser: pipeReader,
		onClose: func() error {
			streamCancel()
			closeHijack()
			return nil
		},
	}, nil
}

func toContainerFileInfo(filePath string, stat container.PathStat, isDir bool) dto.ContainerFileInfo {
	name := stat.Name
	if len(name) == 0 {
		items := strings.Split(strings.TrimSuffix(filePath, "/"), "/")
		name = items[len(items)-1]
	}
	isLink := stat.Mode&os.ModeSymlink != 0
	return dto.ContainerFileInfo{
		Name:    name,
		Path:    filePath,
		IsDir:   isDir,
		IsLink:  isLink,
		LinkTo:  stat.LinkTarget,
		Size:    stat.Size,
		Mode:    stat.Mode.String(),
		ModTime: stat.Mtime.Format(constant.DateTimeLayout),
	}
}

func isContainerDir(cli *client.Client, containerID, targetPath string) (bool, error) {
	checkPath := strings.TrimSuffix(targetPath, "/") + "/."
	_, err := runContainerCommand(cli, containerID, []string{"ls", "-d", "--", checkPath})
	if err != nil {
		return false, err
	}
	return true, nil
}

func stringsToMap(list []string) map[string]string {
	var labelMap = make(map[string]string)
	for _, label := range list {
		if strings.Contains(label, "=") {
			sps := strings.SplitN(label, "=", 2)
			labelMap[sps[0]] = sps[1]
		}
	}
	return labelMap
}
func stringsToMap2(list []string) map[string]*string {
	var labelMap = make(map[string]*string)
	for _, label := range list {
		if strings.Contains(label, "=") {
			sps := strings.SplitN(label, "=", 2)
			labelMap[sps[0]] = &sps[1]
		}
	}
	return labelMap
}

func calculateCPUPercentUnix(stats *container.StatsResponse) float64 {
	cpuPercent := 0.0
	cpuDelta := float64(stats.CPUStats.CPUUsage.TotalUsage) - float64(stats.PreCPUStats.CPUUsage.TotalUsage)
	systemDelta := float64(stats.CPUStats.SystemUsage) - float64(stats.PreCPUStats.SystemUsage)

	if systemDelta > 0.0 && cpuDelta > 0.0 {
		cpuPercent = (cpuDelta / systemDelta) * 100.0
		if len(stats.CPUStats.CPUUsage.PercpuUsage) != 0 {
			cpuPercent = cpuPercent * float64(len(stats.CPUStats.CPUUsage.PercpuUsage))
		}
	}
	return cpuPercent
}
func calculateMemPercentUnix(memStats container.MemoryStats) float64 {
	memPercent := 0.0
	memUsage := calculateMemUsageUnixNoCache(memStats)
	memLimit := float64(memStats.Limit)
	if memUsage > 0.0 && memLimit > 0.0 {
		memPercent = (float64(memUsage) / float64(memLimit)) * 100.0
	}
	return memPercent
}
func calculateMemUsageUnixNoCache(mem container.MemoryStats) uint64 {
	if v, isCgroup1 := mem.Stats["total_inactive_file"]; isCgroup1 && v < mem.Usage {
		return mem.Usage - v
	}
	if v := mem.Stats["inactive_file"]; v < mem.Usage {
		return mem.Usage - v
	}
	return mem.Usage
}
func calculateBlockIO(blkio container.BlkioStats) (blkRead float64, blkWrite float64) {
	for _, bioEntry := range blkio.IoServiceBytesRecursive {
		switch strings.ToLower(bioEntry.Op) {
		case "read":
			blkRead = (blkRead + float64(bioEntry.Value)) / 1024 / 1024
		case "write":
			blkWrite = (blkWrite + float64(bioEntry.Value)) / 1024 / 1024
		}
	}
	return
}
func calculateNetwork(network map[string]container.NetworkStats) (float64, float64) {
	var rx, tx float64

	for _, v := range network {
		rx += float64(v.RxBytes) / 1024
		tx += float64(v.TxBytes) / 1024
	}
	return rx, tx
}

func checkImageExist(client *client.Client, imageItem string) bool {
	return checkImageExistContext(context.Background(), client, imageItem)
}

func checkImageExistContext(ctx context.Context, client *client.Client, imageItem string) bool {
	if client == nil {
		var err error
		client, err = docker.NewDockerClient()
		if err != nil {
			return false
		}
	}
	images, err := client.ImageList(ctx, image.ListOptions{})
	if err != nil {
		return false
	}

	for _, img := range images {
		for _, tag := range img.RepoTags {
			if tag == imageItem || tag == imageItem+":latest" {
				return true
			}
		}
	}
	return false
}

func checkImageLike(client *client.Client, imageName string) bool {
	if client == nil {
		var err error
		client, err = docker.NewDockerClient()
		if err != nil {
			return false
		}
	}
	images, err := client.ImageList(context.Background(), image.ListOptions{})
	if err != nil {
		return false
	}

	for _, img := range images {
		for _, tag := range img.RepoTags {
			parts := strings.Split(tag, "/")
			imageNameWithTag := parts[len(parts)-1]

			if imageNameWithTag == imageName {
				return true
			}
		}
	}
	return false
}

func pullImages(task *task.Task, client *client.Client, imageName string) error {
	return pullImagesContext(context.Background(), task, client, imageName)
}

func pullImagesContext(ctx context.Context, task *task.Task, client *client.Client, imageName string) error {
	dockerCli := docker.NewClientWithExist(client)
	repos, err := imageRepoRepo.List()
	if err != nil {
		return err
	}
	imageRepo := selectImageRepo(imageName, repos)
	if imageRepo == nil || !imageRepo.Auth {
		return dockerCli.PullImageWithProcessContext(ctx, task, imageName)
	}

	options := image.PullOptions{}
	authConfig := registry.AuthConfig{
		Username: imageRepo.Username,
		Password: imageRepo.Password,
	}
	encodedJSON, err := json.Marshal(authConfig)
	if err != nil {
		return err
	}
	options.RegistryAuth = base64.URLEncoding.EncodeToString(encodedJSON)
	return dockerCli.PullImageWithProcessAndOptionsContext(ctx, task, imageName, options)
}

func selectImageRepo(imageName string, repos []model.ImageRepo) *model.ImageRepo {
	var selected *model.ImageRepo
	selectedURLLength := 0
	for i := range repos {
		downloadURL := strings.TrimRight(strings.TrimSpace(repos[i].DownloadUrl), "/")
		if downloadURL == "" || !strings.HasPrefix(imageName, downloadURL+"/") {
			continue
		}
		if len(downloadURL) > selectedURLLength {
			selected = &repos[i]
			selectedURLLength = len(downloadURL)
		}
	}
	return selected
}

func collectContainerListStats(ctx context.Context, cli *client.Client, list []container.Summary) []dto.ContainerListStats {
	data := make([]dto.ContainerListStats, len(list))
	running := make([]int, 0, len(list))
	for i, item := range list {
		data[i].ContainerID = item.ID
		if len(item.Names) > 0 {
			data[i].ContainerName = strings.TrimPrefix(item.Names[0], "/")
		}
		if item.State == "running" {
			running = append(running, i)
		}
	}

	previous := make([]*container.CPUStats, len(list))
	sample := func(indices []int) {
		jobs := make(chan int)
		var wg sync.WaitGroup
		for range min(8, len(indices)) {
			wg.Go(func() {
				for i := range jobs {
					stats := readContainerStats(ctx, cli, list[i].ID)
					if stats == nil {
						continue
					}
					row := &data[i]
					row.MemoryCache = stats.MemoryStats.Stats["cache"]
					row.MemoryUsage = calculateMemUsageUnixNoCache(stats.MemoryStats)
					row.MemoryLimit = stats.MemoryStats.Limit
					row.MemoryPercent = calculateMemPercentUnix(stats.MemoryStats)
					row.PercpuUsage = len(stats.CPUStats.CPUUsage.PercpuUsage)
					if previous[i] == nil {
						cpu := stats.CPUStats
						previous[i] = &cpu
						continue
					}
					stats.PreCPUStats = *previous[i]
					if stats.CPUStats.SystemUsage > stats.PreCPUStats.SystemUsage && stats.CPUStats.CPUUsage.TotalUsage >= stats.PreCPUStats.CPUUsage.TotalUsage {
						row.CPUTotalUsage = stats.CPUStats.CPUUsage.TotalUsage - stats.PreCPUStats.CPUUsage.TotalUsage
						row.SystemUsage = stats.CPUStats.SystemUsage - stats.PreCPUStats.SystemUsage
						row.CPUPercent = calculateCPUPercentUnix(stats)
					}
				}
			})
		}
		for _, i := range indices {
			if ctx.Err() != nil {
				break
			}
			jobs <- i
		}
		close(jobs)
		wg.Wait()
	}

	sample(running)
	running = slices.DeleteFunc(running, func(i int) bool { return previous[i] == nil })
	if len(running) > 0 {
		select {
		case <-ctx.Done():
		case <-time.After(500 * time.Millisecond):
			sample(running)
		}
	}
	return data
}

func readContainerStats(ctx context.Context, cli *client.Client, id string) *container.StatsResponse {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	res, err := cli.ContainerStatsOneShot(ctx, id)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var stats container.StatsResponse
	if err := json.NewDecoder(res.Body).Decode(&stats); err != nil {
		return nil
	}
	return &stats
}

func checkPortStats(ports []dto.PortHelper, checkInUse bool) (nat.PortMap, error) {
	portMap := make(nat.PortMap)
	if len(ports) == 0 {
		return portMap, nil
	}
	for _, port := range ports {
		if strings.Contains(port.ContainerPort, "-") {
			if !strings.Contains(port.HostPort, "-") {
				return portMap, buserr.New("ErrPortRules")
			}
			hostStart, _ := strconv.Atoi(strings.Split(port.HostPort, "-")[0])
			hostEnd, _ := strconv.Atoi(strings.Split(port.HostPort, "-")[1])
			containerStart, _ := strconv.Atoi(strings.Split(port.ContainerPort, "-")[0])
			containerEnd, _ := strconv.Atoi(strings.Split(port.ContainerPort, "-")[1])
			if (hostEnd-hostStart) <= 0 || (containerEnd-containerStart) <= 0 {
				return portMap, buserr.New("ErrPortRules")
			}
			if (containerEnd - containerStart) != (hostEnd - hostStart) {
				return portMap, buserr.New("ErrPortRules")
			}
			for i := 0; i <= hostEnd-hostStart; i++ {
				bindItem := nat.PortBinding{HostPort: strconv.Itoa(hostStart + i), HostIP: port.HostIP}
				portKey := nat.Port(fmt.Sprintf("%d/%s", containerStart+i, port.Protocol))
				if !slices.Contains(portMap[portKey], bindItem) {
					portMap[portKey] = append(portMap[portKey], bindItem)
				}
			}
			for i := hostStart; i <= hostEnd; i++ {
				if checkInUse && common.ScanPortWithIP(port.HostIP, i) {
					return portMap, buserr.WithDetail("ErrPortInUsed", i, nil)
				}
			}
		} else {
			portItem := 0
			if strings.Contains(port.HostPort, "-") {
				portItem, _ = strconv.Atoi(strings.Split(port.HostPort, "-")[0])
			} else {
				portItem, _ = strconv.Atoi(port.HostPort)
			}
			if checkInUse && common.ScanPortWithIP(port.HostIP, portItem) {
				return portMap, buserr.WithDetail("ErrPortInUsed", portItem, nil)
			}
			bindItem := nat.PortBinding{HostPort: strconv.Itoa(portItem), HostIP: port.HostIP}
			portKey := nat.Port(fmt.Sprintf("%s/%s", port.ContainerPort, port.Protocol))
			if !slices.Contains(portMap[portKey], bindItem) {
				portMap[portKey] = append(portMap[portKey], bindItem)
			}
		}
	}
	return portMap, nil
}

func loadConfigInfo(isCreate bool, req dto.ContainerOperate, oldContainer *container.InspectResponse) (*container.Config, *container.HostConfig, *network.NetworkingConfig, error) {
	var config container.Config
	var hostConf container.HostConfig
	if !isCreate {
		config = *oldContainer.Config
		hostConf = *oldContainer.HostConfig
	}
	var networkConf network.NetworkingConfig

	portMap, err := checkPortStats(req.ExposedPorts, isCreate)
	if err != nil {
		return nil, nil, nil, err
	}
	exposed := make(nat.PortSet)
	for port := range portMap {
		exposed[port] = struct{}{}
	}
	config.Image = req.Image
	config.Cmd = req.Cmd
	config.Entrypoint = req.Entrypoint
	config.Env = req.Env
	config.Labels = stringsToMap(req.Labels)
	config.ExposedPorts = exposed
	config.OpenStdin = req.OpenStdin
	config.Tty = req.Tty
	config.Hostname = req.Hostname
	config.Domainname = req.DomainName
	config.User = req.User
	config.WorkingDir = req.WorkingDir

	if len(req.Networks) != 0 {
		networkConf.EndpointsConfig = make(map[string]*network.EndpointSettings)
		for _, item := range req.Networks {
			switch item.Network {
			case "host", "none", "bridge":
				hostConf.NetworkMode = container.NetworkMode(item.Network)
			}
			endpoint := &network.EndpointSettings{
				Links:      append([]string(nil), item.Links...),
				Aliases:    append([]string(nil), item.Aliases...),
				DriverOpts: cloneStringMap(item.DriverOpts),
				GwPriority: item.GwPriority,
				MacAddress: item.MacAddr,
			}
			if item.Ipv4 != "" || item.Ipv6 != "" || len(item.LinkLocalIPs) != 0 {
				endpoint.IPAMConfig = &network.EndpointIPAMConfig{
					IPv4Address:  item.Ipv4,
					IPv6Address:  item.Ipv6,
					LinkLocalIPs: append([]string(nil), item.LinkLocalIPs...),
				}
			}
			networkConf.EndpointsConfig[item.Network] = endpoint
		}
	} else {
		return nil, nil, nil, fmt.Errorf("please set up the network")
	}

	hostConf.Privileged = req.Privileged
	hostConf.AutoRemove = req.AutoRemove
	hostConf.CPUShares = req.CPUShares
	if req.BlkioWeight != nil {
		hostConf.BlkioWeight = *req.BlkioWeight
	}
	hostConf.PublishAllPorts = req.PublishAllPorts
	hostConf.RestartPolicy = container.RestartPolicy{Name: container.RestartPolicyMode(req.RestartPolicy)}
	if req.RestartPolicy == "on-failure" {
		hostConf.RestartPolicy.MaximumRetryCount = 5
	}
	hostConf.NanoCPUs = int64(req.NanoCPUs * 1000000000)
	hostConf.Memory = int64(req.Memory * 1024 * 1024)
	hostConf.MemorySwap = 0
	hostConf.PortBindings = portMap
	hostConf.Binds = []string{}
	hostConf.Mounts = []mount.Mount{}
	hostConf.DNS = req.DNS
	hostConf.ExtraHosts = []string{}
	for _, item := range req.ExtraHosts {
		if len(item.Hostname) == 0 || len(item.IP) == 0 {
			continue
		}
		hostConf.ExtraHosts = append(hostConf.ExtraHosts, fmt.Sprintf("%s:%s", item.Hostname, item.IP))
	}
	config.Volumes = make(map[string]struct{})
	for _, volume := range req.Volumes {
		item := mount.Mount{
			Type:     mount.Type(volume.Type),
			Source:   volume.SourceDir,
			Target:   volume.ContainerDir,
			ReadOnly: volume.Mode == "ro",
		}
		if volume.Type == "bind" {
			item.BindOptions = &mount.BindOptions{
				Propagation: mount.Propagation(volume.Shared),
			}
		}
		hostConf.Mounts = append(hostConf.Mounts, item)
		config.Volumes[volume.ContainerDir] = struct{}{}
	}
	return &config, &hostConf, &networkConf, nil
}

func loadVolumeBinds(binds []container.MountPoint) []dto.VolumeHelper {
	var datas []dto.VolumeHelper
	for _, bind := range binds {
		var volumeItem dto.VolumeHelper
		volumeItem.Type = string(bind.Type)
		if bind.Type == "volume" {
			volumeItem.SourceDir = bind.Name
		} else {
			volumeItem.SourceDir = bind.Source
		}
		volumeItem.ContainerDir = bind.Destination
		volumeItem.Mode = "ro"
		if bind.RW {
			volumeItem.Mode = "rw"
		}
		volumeItem.Shared = string(bind.Propagation)
		datas = append(datas, volumeItem)
	}
	return datas
}

func loadPortByInspect(id string, client *client.Client) ([]container.Port, error) {
	containerItem, err := client.ContainerInspect(context.Background(), id)
	if err != nil {
		return nil, err
	}
	var itemPorts []container.Port
	for key, val := range containerItem.ContainerJSONBase.HostConfig.PortBindings {
		if !strings.Contains(string(key), "/") {
			continue
		}
		item := strings.Split(string(key), "/")
		itemPort, _ := strconv.ParseUint(item[0], 10, 16)

		for _, itemVal := range val {
			publicPort, _ := strconv.ParseUint(itemVal.HostPort, 10, 16)
			itemPorts = append(itemPorts, container.Port{PrivatePort: uint16(itemPort), Type: item[1], PublicPort: uint16(publicPort), IP: itemVal.HostIP})
		}
	}
	return itemPorts, nil
}
func transPortToStr(ports []container.Port) []string {
	return docker.SimplifyPorts(ports)
}

func loadComposeCount(client *client.Client) int {
	options := container.ListOptions{All: true}
	options.Filters = filters.NewArgs()
	options.Filters.Add("label", composeProjectLabel)
	list, err := client.ContainerList(context.Background(), options)
	if err != nil {
		return 0
	}
	composeCreatedByLocal, _ := composeRepo.ListRecord()
	composeMap := make(map[string]struct{})
	for _, container := range list {
		if name, ok := container.Labels[composeProjectLabel]; ok {
			if _, has := composeMap[name]; !has {
				composeMap[name] = struct{}{}
			}
		}
	}
	for _, compose := range composeCreatedByLocal {
		if len(compose.Path) == 0 {
			continue
		}
		if _, has := composeMap[compose.Name]; !has {
			composeMap[compose.Name] = struct{}{}
		}
	}

	return len(composeMap)
}
func loadContainerPortForInfo(itemPorts []container.Port) []dto.PortHelper {
	var exposedPorts []dto.PortHelper
	seenPorts := make(map[dto.PortHelper]struct{})
	ports := transPortToStr(itemPorts)
	for _, item := range ports {
		itemStr := strings.Split(item, "->")
		if len(itemStr) < 2 {
			continue
		}
		var itemPort dto.PortHelper
		lastIndex := strings.LastIndex(itemStr[0], ":")
		if lastIndex == -1 {
			itemPort.HostPort = itemStr[0]
		} else {
			itemPort.HostIP = itemStr[0][0:lastIndex]
			itemPort.HostPort = itemStr[0][lastIndex+1:]
		}
		itemContainer := strings.Split(itemStr[1], "/")
		if len(itemContainer) != 2 {
			continue
		}
		itemPort.ContainerPort = itemContainer[0]
		itemPort.Protocol = itemContainer[1]
		if _, exists := seenPorts[itemPort]; exists {
			continue
		}
		seenPorts[itemPort] = struct{}{}
		exposedPorts = append(exposedPorts, itemPort)
	}
	return exposedPorts
}

func searchWithFilter(req dto.PageContainer, containers []container.Summary) []dto.ContainerInfo {
	byID := loadDescriptionsByID("container")

	records := make([]dto.ContainerInfo, 0, len(containers))
	for _, item := range containers {
		if req.ExcludeAppStore && item.Labels[composeCreatedBy] == "Apps" {
			continue
		}
		if req.State != "all" && item.State != req.State {
			continue
		}
		if req.Name != "" && !strings.Contains(item.Names[0][1:], req.Name) &&
			!strings.Contains(item.Image, req.Name) && !strings.Contains(byID[item.ID].Description, req.Name) {
			continue
		}
		composeName, isFromCompose := item.Labels[composeProjectLabel]
		isFromApp := item.Labels[composeCreatedBy] == "Apps"
		if isFromApp {
			composeName = ""
		}
		exposePorts := transPortToStr(item.Ports)
		desc := byID[item.ID]
		info := dto.ContainerInfo{
			Description:   desc.Description,
			IsPinned:      desc.IsPinned,
			ContainerID:   item.ID,
			CreateTime:    time.Unix(item.Created, 0).Format(constant.DateTimeLayout),
			Name:          item.Names[0][1:],
			Ports:         exposePorts,
			ImageId:       strings.Split(item.ImageID, ":")[1],
			ImageName:     item.Image,
			State:         item.State,
			RunTime:       item.Status,
			IsFromApp:     isFromApp,
			IsFromCompose: isFromCompose,
			ComposeName:   composeName,
		}
		if item.NetworkSettings != nil && len(item.NetworkSettings.Networks) > 0 {
			networks := make([]string, 0, len(item.NetworkSettings.Networks))
			for key := range item.NetworkSettings.Networks {
				networks = append(networks, item.NetworkSettings.Networks[key].IPAddress)
			}
			sort.Strings(networks)
			info.Network = networks
		}
		records = append(records, info)
	}
	return records
}

func sortContainerRecords(records []dto.ContainerInfo, req dto.PageContainer) {
	slices.SortFunc(records, func(a, b dto.ContainerInfo) int {
		if a.IsPinned != b.IsPinned {
			if a.IsPinned {
				return -1
			}
			return 1
		}
		var order int
		switch req.OrderBy {
		case "name":
			order = strings.Compare(a.Name, b.Name)
		case "imageName":
			order = strings.Compare(cmp.Or(a.SourceImage, a.ImageName), cmp.Or(b.SourceImage, b.ImageName))
		case "state":
			order = strings.Compare(a.State, b.State)
		default:
			order = strings.Compare(a.CreateTime, b.CreateTime)
		}
		if req.Order != constant.OrderAsc {
			order = -order
		}
		return cmp.Or(order, strings.Compare(a.Name, b.Name), strings.Compare(a.ContainerID, b.ContainerID))
	})
}
