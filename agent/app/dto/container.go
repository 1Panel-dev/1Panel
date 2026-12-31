package dto

import (
	"time"
)

type PageContainer struct {
	PageInfo
	Name            string `json:"name"`
	State           string `json:"state" validate:"required,oneof=all created running paused restarting removing exited dead"`
	OrderBy         string `json:"orderBy" validate:"required,oneof=name imageName createdAt state"`
	Order           string `json:"order" validate:"required,oneof=null ascending descending"`
	Filters         string `json:"filters"`
	ExcludeAppStore bool   `json:"excludeAppStore"`
}

type PageContainerResource struct {
	SearchWithPage
	OrderBy string `json:"orderBy" validate:"omitempty,oneof=name driver createdAt"`
	Order   string `json:"order" validate:"omitempty,oneof=null ascending descending"`
}

type InspectReq struct {
	ID     string `json:"id" validate:"required"`
	Type   string `json:"type" validate:"required"`
	Detail string `json:"detail"`
}

type ContainerInfo struct {
	CheckStatus   string `json:"checkStatus"`
	SourceImage   string `json:"sourceImage,omitempty"`
	LatestVersion string `json:"latestVersion"`
	TargetImage   string `json:"targetImage"`
	HasUpdate     bool   `json:"hasUpdate"`
	ContainerID   string `json:"containerID"`
	Name          string `json:"name"`
	ImageId       string `json:"imageID"`
	ImageName     string `json:"imageName"`
	CreateTime    string `json:"createTime"`
	State         string `json:"state"`
	RunTime       string `json:"runTime"`

	Network []string `json:"network"`
	Ports   []string `json:"ports"`

	IsFromApp     bool `json:"isFromApp"`
	IsFromCompose bool `json:"isFromCompose"`

	AppName        string   `json:"appName"`
	AppInstallName string   `json:"appInstallName"`
	ComposeName    string   `json:"composeName"`
	Websites       []string `json:"websites"`

	IsPinned    bool   `json:"isPinned"`
	Description string `json:"description"`
}

type ContainerOptions struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

type ContainerFileReq struct {
	ContainerID string `json:"containerID" validate:"required"`
	Path        string `json:"path" validate:"required"`
}

type ContainerFileBatchDeleteReq struct {
	ContainerID string   `json:"containerID" validate:"required"`
	Paths       []string `json:"paths" validate:"required,min=1,dive,required"`
}

type ContainerFileInfo struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"isDir"`
	IsLink  bool   `json:"isLink"`
	LinkTo  string `json:"linkTo"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime string `json:"modTime"`
}

type ContainerFileContent struct {
	Content   string `json:"content"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
	IsBinary  bool   `json:"isBinary"`
}

type ContainerStatus struct {
	Created    int `json:"created"`
	Running    int `json:"running"`
	Paused     int `json:"paused"`
	Restarting int `json:"restarting"`
	Removing   int `json:"removing"`
	Exited     int `json:"exited"`
	Dead       int `json:"dead"`

	ContainerCount       int `json:"containerCount"`
	ComposeCount         int `json:"composeCount"`
	ComposeTemplateCount int `json:"composeTemplateCount"`
	ImageCount           int `json:"imageCount"`
	NetworkCount         int `json:"networkCount"`
	VolumeCount          int `json:"volumeCount"`
	RepoCount            int `json:"repoCount"`
}
type ResourceLimit struct {
	CPU    int    `json:"cpu"`
	Memory uint64 `json:"memory"`
}

type ContainerGPUDevices struct {
	ModelGPUDevices
	Detected    bool `json:"detected"`
	Unsupported bool `json:"unsupported,omitempty"`
}

type ContainerOperate struct {
	GPU         *ModelGPUConfig `json:"gpu,omitempty"`
	GPUReadOnly bool            `json:"gpuReadOnly,omitempty"`
	TaskID      string          `json:"taskID"`
	ForcePull   bool            `json:"forcePull"`
	Name        string          `json:"name" validate:"required"`
	Image       string          `json:"image" validate:"required"`

	Hostname   string             `json:"hostname"`
	DomainName string             `json:"domainName"`
	DNS        []string           `json:"dns"`
	Networks   []ContainerNetwork `json:"networks"`

	PublishAllPorts bool           `json:"publishAllPorts"`
	ExposedPorts    []PortHelper   `json:"exposedPorts"`
	Tty             bool           `json:"tty"`
	OpenStdin       bool           `json:"openStdin"`
	WorkingDir      string         `json:"workingDir"`
	User            string         `json:"user"`
	Cmd             []string       `json:"cmd"`
	Entrypoint      []string       `json:"entrypoint"`
	CPUShares       int64          `json:"cpuShares"`
	BlkioWeight     *uint16        `json:"blkioWeight,omitempty" validate:"omitempty,eq=0|gte=10,lte=1000"`
	NanoCPUs        float64        `json:"nanoCPUs"`
	Memory          float64        `json:"memory"`
	Privileged      bool           `json:"privileged"`
	AutoRemove      bool           `json:"autoRemove"`
	Volumes         []VolumeHelper `json:"volumes"`
	ExtraHosts      []ExtraHost    `json:"extraHosts"`
	Labels          []string       `json:"labels"`
	Env             []string       `json:"env"`
	RestartPolicy   string         `json:"restartPolicy"`
}

type ExtraHost struct {
	Hostname string `json:"hostname"`
	IP       string `json:"ip"`
}
type ContainerNetwork struct {
	Network      string            `json:"network"`
	Ipv4         string            `json:"ipv4"`
	Ipv6         string            `json:"ipv6"`
	MacAddr      string            `json:"macAddr"`
	Links        []string          `json:"links"`
	Aliases      []string          `json:"aliases"`
	DriverOpts   map[string]string `json:"driverOpts"`
	GwPriority   int               `json:"gwPriority"`
	LinkLocalIPs []string          `json:"linkLocalIPs"`
}

type ContainerCreateByCommand struct {
	TaskID  string `json:"taskID"`
	Command string `json:"command"`
}

type ContainerUpgrade struct {
	TaskID    string   `json:"taskID"`
	Names     []string `json:"names" validate:"required"`
	Image     string   `json:"image" validate:"required"`
	ForcePull bool     `json:"forcePull"`
}

type ContainerItemStats struct {
	SizeRw     int64 `json:"sizeRw"`
	SizeRootFs int64 `json:"sizeRootFs"`

	ContainerUsage        int64 `json:"containerUsage"`
	ContainerReclaimable  int64 `json:"containerReclaimable"`
	ImageUsage            int64 `json:"imageUsage"`
	ImageReclaimable      int64 `json:"imageReclaimable"`
	VolumeUsage           int64 `json:"volumeUsage"`
	VolumeReclaimable     int64 `json:"volumeReclaimable"`
	BuildCacheUsage       int64 `json:"buildCacheUsage"`
	BuildCacheReclaimable int64 `json:"buildCacheReclaimable"`
}
type ContainerListStats struct {
	ContainerID   string `json:"containerID"`
	ContainerName string `json:"containerName"`

	CPUTotalUsage uint64  `json:"cpuTotalUsage"`
	SystemUsage   uint64  `json:"systemUsage"`
	CPUPercent    float64 `json:"cpuPercent"`
	PercpuUsage   int     `json:"percpuUsage"`

	MemoryCache   uint64  `json:"memoryCache"`
	MemoryUsage   uint64  `json:"memoryUsage"`
	MemoryLimit   uint64  `json:"memoryLimit"`
	MemoryPercent float64 `json:"memoryPercent"`
}

type ContainerStats struct {
	CPUPercent float64 `json:"cpuPercent"`
	Memory     float64 `json:"memory"`
	Cache      float64 `json:"cache"`
	IORead     float64 `json:"ioRead"`
	IOWrite    float64 `json:"ioWrite"`
	NetworkRX  float64 `json:"networkRX"`
	NetworkTX  float64 `json:"networkTX"`

	ShotTime time.Time `json:"shotTime"`
}

type VolumeHelper struct {
	Type         string `json:"type"`
	SourceDir    string `json:"sourceDir"`
	ContainerDir string `json:"containerDir"`
	Mode         string `json:"mode"`
	Shared       string `json:"shared"`
}
type PortHelper struct {
	HostIP        string `json:"hostIP"`
	HostPort      string `json:"hostPort"`
	ContainerPort string `json:"containerPort"`
	Protocol      string `json:"protocol"`
}

type ContainerOperation struct {
	TaskID    string   `json:"taskID"`
	Names     []string `json:"names" validate:"required"`
	Operation string   `json:"operation" validate:"required,oneof=up start stop restart kill pause unpause remove"`
}

type ContainerRename struct {
	Name    string `json:"name" validate:"required"`
	NewName string `json:"newName" validate:"required"`
}

type ContainerCommit struct {
	ContainerId   string `json:"containerID" validate:"required"`
	ContainerName string `json:"containerName"`
	NewImageName  string `json:"newImageName"`
	Comment       string `json:"comment"`
	Author        string `json:"author"`
	Pause         bool   `json:"pause"`

	TaskID string `json:"taskID"`
}

type ContainerPrune struct {
	TaskID     string `json:"taskID"`
	PruneType  string `json:"pruneType" validate:"required,oneof=container image volume network buildcache"`
	WithTagAll bool   `json:"withTagAll"`
}

type Network struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Labels     []string  `json:"labels"`
	Driver     string    `json:"driver"`
	IPAMDriver string    `json:"ipamDriver"`
	Subnet     string    `json:"subnet"`
	Gateway    string    `json:"gateway"`
	CreatedAt  time.Time `json:"createdAt"`
	Attachable bool      `json:"attachable"`
}
type NetworkCreate struct {
	Name       string          `json:"name" validate:"required"`
	Driver     string          `json:"driver" validate:"required"`
	Options    []string        `json:"options"`
	Ipv4       bool            `json:"ipv4"`
	Subnet     string          `json:"subnet"`
	Gateway    string          `json:"gateway"`
	IPRange    string          `json:"ipRange"`
	AuxAddress []SettingUpdate `json:"auxAddress"`

	Ipv6         bool            `json:"ipv6"`
	SubnetV6     string          `json:"subnetV6"`
	GatewayV6    string          `json:"gatewayV6"`
	IPRangeV6    string          `json:"ipRangeV6"`
	AuxAddressV6 []SettingUpdate `json:"auxAddressV6"`
	Labels       []string        `json:"labels"`
}

type Volume struct {
	Name       string         `json:"name"`
	Labels     []VolumeOption `json:"labels"`
	Driver     string         `json:"driver"`
	Mountpoint string         `json:"mountpoint"`
	CreatedAt  time.Time      `json:"createdAt"`
	Options    []VolumeOption `json:"options"`
}
type VolumeCreate struct {
	Name    string   `json:"name" validate:"required"`
	Driver  string   `json:"driver" validate:"required"`
	Options []string `json:"options"`
	Labels  []string `json:"labels"`
}
type VolumeOption struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}
type BatchDelete struct {
	TaskID string   `json:"taskID"`
	Force  bool     `json:"force"`
	Names  []string `json:"names" validate:"required"`
}

type PageCompose struct {
	SearchWithPage
	GroupID uint   `json:"groupID"`
	OrderBy string `json:"orderBy"`
	Order   string `json:"order"`
}

type ComposeInfo struct {
	GroupID           uint               `json:"groupID"`
	Name              string             `json:"name"`
	CreatedAt         string             `json:"createdAt"`
	CreatedBy         string             `json:"createdBy"`
	ContainerCount    int                `json:"containerCount"`
	RunningCount      int                `json:"runningCount"`
	ConfigFile        string             `json:"configFile"`
	Workdir           string             `json:"workdir"`
	ComposeFileExists bool               `json:"composeFileExists"`
	IsPinned          bool               `json:"isPinned"`
	Path              string             `json:"path"`
	Containers        []ComposeContainer `json:"containers"`
	Env               string             `json:"env"`
}
type ComposeContainer struct {
	ContainerID string   `json:"containerID"`
	Name        string   `json:"name"`
	CreateTime  string   `json:"createTime"`
	State       string   `json:"state"`
	Ports       []string `json:"ports"`
}
type ComposeCreate struct {
	GroupID   uint   `json:"groupID"`
	TaskID    string `json:"taskID"`
	Name      string `json:"name"`
	DirName   string `json:"dirName"`
	From      string `json:"from" validate:"required,oneof=edit path template"`
	File      string `json:"file"`
	Path      string `json:"path"`
	Template  uint   `json:"template"`
	Env       string `json:"env"`
	ForcePull bool   `json:"forcePull"`
}
type ComposeOperation struct {
	Build     bool   `json:"build"`
	TaskID    string `json:"taskID"`
	ForcePull bool   `json:"forcePull"`
	Name      string `json:"name" validate:"required"`
	Path      string `json:"path"`
	Operation string `json:"operation" validate:"required,oneof=up start restart stop down delete rebuild"`
	WithFile  bool   `json:"withFile"`
	Force     bool   `json:"force"`
}
type ComposeUpdate struct {
	TaskID     string `json:"taskID"`
	Name       string `json:"name" validate:"required"`
	Path       string `json:"path" validate:"required"`
	DetailPath string `json:"detailPath"`
	Content    string `json:"content" validate:"required"`
	Env        string `json:"env"`
	ForcePull  bool   `json:"forcePull"`
}
type ComposeGroup struct {
	Names   []string `json:"names" validate:"required,min=1,dive,required"`
	GroupID uint     `json:"groupID" validate:"required"`
}
type ComposePin struct {
	Name     string `json:"name" validate:"required"`
	IsPinned bool   `json:"isPinned"`
}
type ComposeLogClean struct {
	Name       string `json:"name" validate:"required"`
	Path       string `json:"path" validate:"required"`
	DetailPath string `json:"detailPath"`
}

type ContainerLog struct {
	Container     string `json:"container" validate:"required"`
	Since         string `json:"since"`
	Tail          uint   `json:"tail"`
	Timestamp     bool   `json:"timestamp"`
	ContainerType string `json:"containerType"`
}

type StreamLog struct {
	Compose   string
	Container string
	Since     string
	Follow    bool
	Tail      string
	Timestamp bool
	Type      string
}
