package request

import (
	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
)

type AppSearch struct {
	dto.PageInfo
	Name            string   `json:"name"`
	Tags            []string `json:"tags"`
	Type            string   `json:"type"`
	Recommend       bool     `json:"recommend"`
	Resource        string   `json:"resource"`
	ShowCurrentArch bool     `json:"showCurrentArch"`
}

type AppInstallCreate struct {
	AppDetailId uint                   `json:"appDetailId" validate:"required"`
	Params      map[string]interface{} `json:"params"`
	Name        string                 `json:"name" validate:"required"`
	Services    map[string]string      `json:"services"`
	TaskID      string                 `json:"taskID"`
	GPU         *dto.ModelGPUConfig    `json:"gpu"`

	GPUImageType string `json:"-"`

	SyncModelAccount        *bool  `json:"syncModelAccount"`
	ModelAccountBaseURLType string `json:"modelAccountBaseURLType" validate:"omitempty,oneof=container localhost systemIP custom"`
	ModelAccountBaseURL     string `json:"modelAccountBaseURL"`

	AppContainerConfig
	NodePushConfig
}

type NodePushConfig struct {
	Nodes    []string `json:"nodes"`
	PushNode bool     `json:"pushNode"`
	AppKey   string   `json:"appKey"`
	Version  string   `json:"version"`
}

type AppContainerConfig struct {
	Advanced      bool    `json:"advanced"`
	CpuQuota      float64 `json:"cpuQuota"`
	CPUShares     *int    `json:"cpuShares,omitempty" validate:"omitempty,eq=0|gte=2,lte=262144"`
	BlkioWeight   *int    `json:"blkioWeight,omitempty" validate:"omitempty,eq=0|gte=10,lte=1000"`
	MemoryLimit   float64 `json:"memoryLimit"`
	MemoryUnit    string  `json:"memoryUnit"`
	ContainerName string  `json:"containerName"`
	AllowPort     bool    `json:"allowPort"`
	EditCompose   bool    `json:"editCompose"`
	DockerCompose string  `json:"dockerCompose"`
	HostMode      bool    `json:"hostMode"`
	PullImage     bool    `json:"pullImage"`
	GpuConfig     bool    `json:"gpuConfig"`
	WebUI         string  `json:"webUI"`
	Type          string  `json:"type"`
	SpecifyIP     string  `json:"specifyIP"`
	RestartPolicy string  `json:"restartPolicy" validate:"omitempty,oneof=always unless-stopped no on-failure"`

	KeepServiceName         bool `json:"-"`
	SkipComposeCommonConfig bool `json:"-"`
	UseLifecycleScripts     bool `json:"-"`
}

type AppInstalledSearch struct {
	dto.PageInfo
	Type          string   `json:"type"`
	Name          string   `json:"name"`
	Tags          []string `json:"tags"`
	Update        bool     `json:"update"`
	Unused        bool     `json:"unused"`
	All           bool     `json:"all"`
	Sync          bool     `json:"sync"`
	SyncDatabases bool     `json:"syncDatabases"`
	CheckUpdate   bool     `json:"checkUpdate"`
	AppStore      bool     `json:"appStore"`
}

type AppInstalledInfo struct {
	Key  string `json:"key" validate:"required"`
	Name string `json:"name"`
}

type AppBackupSearch struct {
	dto.PageInfo
	AppInstallID uint `json:"appInstallID"`
}

type AppBackupDelete struct {
	Ids []uint `json:"ids"`
}

type AppInstalledOperate struct {
	FeishuTransition *dto.AgentFeishuTransition `json:"feishuTransition,omitempty"`
	InstallId        uint                       `json:"installId" validate:"required"`
	BackupId         uint                       `json:"backupId"`
	DetailId         uint                       `json:"detailId"`
	Operate          constant.AppOperate        `json:"operate" validate:"required"`
	ForceDelete      bool                       `json:"forceDelete"`
	DeleteBackup     bool                       `json:"deleteBackup"`
	DeleteDB         bool                       `json:"deleteDB"`
	Backup           bool                       `json:"backup"`
	PullImage        bool                       `json:"pullImage"`
	DockerCompose    string                     `json:"dockerCompose"`
	TaskID           string                     `json:"taskID"`
	DeleteImage      bool                       `json:"deleteImage"`
	Favorite         bool                       `json:"favorite"`

	TrackClusterLifecycle bool `json:"trackClusterLifecycle,omitempty"`
	UseLifecycleScripts   bool `json:"-"`
}

type AppInstallUpgrade struct {
	FeishuTransition *dto.AgentFeishuTransition `json:"feishuTransition,omitempty"`
	InstallID        uint                       `json:"installId"`
	DetailID         uint                       `json:"detailId"`
	Backup           bool                       `json:"backup"`
	PullImage        bool                       `json:"pullImage"`
	DeleteImage      bool                       `json:"deleteImage"`
	DockerCompose    string                     `json:"dockerCompose"`
	TaskID           string                     `json:"taskID"`
}

type AppInstallDelete struct {
	Install      model.AppInstall
	DeleteBackup bool   `json:"deleteBackup"`
	ForceDelete  bool   `json:"forceDelete"`
	DeleteDB     bool   `json:"deleteDB"`
	DeleteImage  bool   `json:"deleteImage"`
	TaskID       string `json:"taskID"`

	UseLifecycleScripts bool `json:"-"`
}

type AppInstalledUpdate struct {
	GPU                     *dto.ModelGPUConfig    `json:"gpu"`
	SyncModelAccount        *bool                  `json:"syncModelAccount"`
	ModelAccountBaseURLType string                 `json:"modelAccountBaseURLType" validate:"omitempty,oneof=container localhost systemIP custom"`
	ModelAccountBaseURL     string                 `json:"modelAccountBaseURL"`
	InstallId               uint                   `json:"installId" validate:"required"`
	Params                  map[string]interface{} `json:"params" validate:"required"`
	TaskID                  string                 `json:"-"`
	AppContainerConfig
}

type AppConfigUpdate struct {
	InstallID uint   `json:"installID" validate:"required"`
	WebUI     string `json:"webUI"`
}

type AppInstalledIgnoreUpgrade struct {
	DetailID uint   `json:"detailID"  validate:"required"`
	Operate  string `json:"operate"   validate:"required,oneof=cancel ignore"`
}

type PortUpdate struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Port int64  `json:"port"`
}

type AppUpdateVersion struct {
	AppInstallID  uint   `json:"appInstallID" validate:"required"`
	UpdateVersion string `json:"updateVersion"`
	LoadCompose   *bool  `json:"loadCompose,omitempty"`
}

type AppInstallSortItem struct {
	InstallID uint `json:"installID"`
	SortOrder int  `json:"sortOrder"`
}

type AppInstallSort struct {
	Items []AppInstallSortItem `json:"items" validate:"required"`
}
