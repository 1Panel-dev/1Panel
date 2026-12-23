package dto

import "time"

type DashboardBase struct {
	WebsiteNumber      int `json:"websiteNumber"`
	AgentNumber        int `json:"agentNumber"`
	DatabaseNumber     int `json:"databaseNumber"`
	CronjobNumber      int `json:"cronjobNumber"`
	AppInstalledNumber int `json:"appInstalledNumber"`

	Hostname             string `json:"hostname"`
	OS                   string `json:"os"`
	Platform             string `json:"platform"`
	PlatformFamily       string `json:"platformFamily"`
	PlatformVersion      string `json:"platformVersion"`
	PrettyDistro         string `json:"prettyDistro"`
	KernelArch           string `json:"kernelArch"`
	KernelVersion        string `json:"kernelVersion"`
	VirtualizationSystem string `json:"virtualizationSystem"`
	IpV4Addr             string `json:"ipV4Addr"`
	SystemProxy          string `json:"systemProxy"`

	CPUCores        int     `json:"cpuCores"`
	CPULogicalCores int     `json:"cpuLogicalCores"`
	CPUModelName    string  `json:"cpuModelName"`
	CPUMhz          float64 `json:"cpuMhz"`

	QuickJumps  []QuickJump      `json:"quickJump"`
	CurrentInfo DashboardCurrent `json:"currentInfo"`
}

type ChangeQuicks struct {
	Quicks []QuickVisibility `json:"quicks" validate:"required,dive"`
}

type QuickVisibility struct {
	ID     uint `json:"id" validate:"required"`
	IsShow bool `json:"isShow"`
}

type QuickDirectoryCreate struct {
	Path  string `json:"path" validate:"required"`
	Alias string `json:"alias"`
}

type QuickDirectoryDelete struct {
	ID     uint `json:"id" validate:"required"`
	Legacy bool `json:"legacy"`
}

type QuickDirectoryUpdate struct {
	QuickDirectoryDelete
	QuickDirectoryCreate
}

type QuickJump struct {
	ID        uint   `json:"id"`
	Name      string `json:"name"`
	Alias     string `json:"alias"`
	Title     string `json:"title"`
	Detail    string `json:"detail"`
	Recommend int    `json:"recommend"`
	IsShow    bool   `json:"isShow"`
	Router    string `json:"router"`
}

type OsInfo struct {
	OS             string `json:"os"`
	Platform       string `json:"platform"`
	PlatformFamily string `json:"platformFamily"`
	KernelArch     string `json:"kernelArch"`
	KernelVersion  string `json:"kernelVersion"`
	PrettyDistro   string `json:"prettyDistro"`

	DiskSize int64 `json:"diskSize"`
}

type NodeGPU struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Index          int      `json:"index"`
	Utilization    *float64 `json:"utilization"`
	Temperature    *float64 `json:"temperature"`
	MemoryUsedMiB  *float64 `json:"memoryUsedMiB"`
	MemoryTotalMiB *float64 `json:"memoryTotalMiB"`
	SharedMemory   bool     `json:"sharedMemory,omitempty"`
}

type NodeCurrent struct {
	GPUs           []NodeGPU `json:"gpus,omitempty"`
	GPUUnavailable bool      `json:"gpuUnavailable,omitempty"`

	Load1            float64 `json:"load1"`
	Load5            float64 `json:"load5"`
	Load15           float64 `json:"load15"`
	LoadUsagePercent float64 `json:"loadUsagePercent"`

	CPUUsedPercent     float64   `json:"cpuUsedPercent"`
	CPUUsed            float64   `json:"cpuUsed"`
	CPUTotal           int       `json:"cpuTotal"`
	CPUDetailedPercent []float64 `json:"cpuDetailedPercent"`

	MemoryTotal       uint64  `json:"memoryTotal"`
	MemoryAvailable   uint64  `json:"memoryAvailable"`
	MemoryUsed        uint64  `json:"memoryUsed"`
	MemoryUsedPercent float64 `json:"memoryUsedPercent"`

	SwapMemoryTotal       uint64  `json:"swapMemoryTotal"`
	SwapMemoryAvailable   uint64  `json:"swapMemoryAvailable"`
	SwapMemoryUsed        uint64  `json:"swapMemoryUsed"`
	SwapMemoryUsedPercent float64 `json:"swapMemoryUsedPercent"`
}

type DashboardCurrent struct {
	Uptime          uint64      `json:"uptime"`
	TimeSinceUptime string      `json:"timeSinceUptime"`
	RunningTime     RunningTime `json:"runningTime"`

	Procs uint64 `json:"procs"`

	Load1            float64 `json:"load1"`
	Load5            float64 `json:"load5"`
	Load15           float64 `json:"load15"`
	LoadUsagePercent float64 `json:"loadUsagePercent"`

	CPUPercent         []float64 `json:"cpuPercent"`
	CPUUsedPercent     float64   `json:"cpuUsedPercent"`
	CPUUsed            float64   `json:"cpuUsed"`
	CPUTotal           int       `json:"cpuTotal"`
	CPUDetailedPercent []float64 `json:"cpuDetailedPercent"`

	MemoryTotal       uint64  `json:"memoryTotal"`
	MemoryUsed        uint64  `json:"memoryUsed"`
	MemoryFree        uint64  `json:"memoryFree"`
	MemoryShard       uint64  `json:"memoryShard"`
	MemoryCache       uint64  `json:"memoryCache"`
	MemoryAvailable   uint64  `json:"memoryAvailable"`
	MemoryUsedPercent float64 `json:"memoryUsedPercent"`

	SwapMemoryTotal       uint64  `json:"swapMemoryTotal"`
	SwapMemoryAvailable   uint64  `json:"swapMemoryAvailable"`
	SwapMemoryUsed        uint64  `json:"swapMemoryUsed"`
	SwapMemoryUsedPercent float64 `json:"swapMemoryUsedPercent"`

	IOReadBytes  uint64 `json:"ioReadBytes"`
	IOWriteBytes uint64 `json:"ioWriteBytes"`
	IOCount      uint64 `json:"ioCount"`
	IOReadTime   uint64 `json:"ioReadTime"`
	IOWriteTime  uint64 `json:"ioWriteTime"`

	DiskData []DiskInfo `json:"diskData"`

	NetBytesSent uint64 `json:"netBytesSent"`
	NetBytesRecv uint64 `json:"netBytesRecv"`

	GPUData []GPUInfo `json:"gpuData"`
	NPUData []NPUInfo `json:"npuData"`
	XPUData []XPUInfo `json:"xpuData"`

	TopCPUItems []Process `json:"topCPUItems"`
	TopMemItems []Process `json:"topMemItems"`

	ShotTime time.Time `json:"shotTime"`
}

type RunningTime struct {
	Days    uint64 `json:"days"`
	Hours   uint64 `json:"hours"`
	Minutes uint64 `json:"minutes"`
	Seconds uint64 `json:"seconds"`
}

type AppLauncherSync struct {
	Keys []string `json:"keys"`
}

type DiskInfo struct {
	Path        string  `json:"path"`
	Type        string  `json:"type"`
	Device      string  `json:"device"`
	Total       uint64  `json:"total"`
	Free        uint64  `json:"free"`
	Used        uint64  `json:"used"`
	UsedPercent float64 `json:"usedPercent"`

	InodesTotal       uint64  `json:"inodesTotal"`
	InodesUsed        uint64  `json:"inodesUsed"`
	InodesFree        uint64  `json:"inodesFree"`
	InodesUsedPercent float64 `json:"inodesUsedPercent"`
}

type GPUInfo struct {
	SharedMemory     bool   `json:"sharedMemory"`
	Type             string `json:"type"`
	Index            uint   `json:"index"`
	NPUIndex         uint   `json:"npuIndex"`
	ChipIndex        uint   `json:"chipIndex"`
	ProductName      string `json:"productName"`
	BusID            string `json:"busID"`
	GPUUtil          string `json:"gpuUtil"`
	Temperature      string `json:"temperature"`
	PerformanceState string `json:"performanceState"`
	PowerUsage       string `json:"powerUsage"`
	PowerDraw        string `json:"powerDraw"`
	MaxPowerLimit    string `json:"maxPowerLimit"`
	MemoryUsage      string `json:"memoryUsage"`
	MemoryUtil       string `json:"memoryUtil,omitempty"`
	MemUsed          string `json:"memUsed"`
	MemTotal         string `json:"memTotal"`
	FanSpeed         string `json:"fanSpeed"`
}

type NPUInfo struct {
	Type           string `json:"type"`
	Index          uint   `json:"index"`
	NPUIndex       uint   `json:"npuIndex"`
	ChipIndex      uint   `json:"chipIndex"`
	ProductName    string `json:"productName"`
	BusID          string `json:"busID"`
	Health         string `json:"health"`
	Temperature    string `json:"temperature"`
	PowerDraw      string `json:"powerDraw"`
	AICore         string `json:"aiCore"`
	MemUsed        string `json:"memUsed"`
	MemTotal       string `json:"memTotal"`
	MemoryUsed     string `json:"memoryUsed"`
	MemoryTotal    string `json:"memoryTotal"`
	HBMUsed        string `json:"hbmUsed"`
	HBMTotal       string `json:"hbmTotal"`
	HugepagesUsed  string `json:"hugepagesUsed"`
	HugepagesTotal string `json:"hugepagesTotal"`
}

type AppLauncher struct {
	Key         string `json:"key"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Icon        string `json:"icon"`
	Limit       int    `json:"limit"`
	Description string `json:"description"`
	Recommend   int    `json:"recommend"`

	IsInstall   bool            `json:"isInstall"`
	IsRecommend bool            `json:"isRecommend"`
	Detail      []InstallDetail `json:"detail"`
}

type InstallDetail struct {
	InstallID uint   `json:"installID"`
	DetailID  uint   `json:"detailID"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	Path      string `json:"path"`
	Status    string `json:"status"`
	WebUI     string `json:"webUI"`
	HttpPort  int    `json:"httpPort"`
	HttpsPort int    `json:"httpsPort"`
}

type LauncherOption struct {
	Key    string `json:"key"`
	IsShow bool   `json:"isShow"`
}

type XPUInfo struct {
	DeviceID      int    `json:"deviceID"`
	DeviceName    string `json:"deviceName"`
	PciBdfAddress string `json:"pciBdfAddress"`
	Memory        string `json:"memory"`
	Temperature   string `json:"temperature"`
	GPUUtil       string `json:"gpuUtil"`
	MemoryUsed    string `json:"memoryUsed"`
	Power         string `json:"power"`
	MemoryUtil    string `json:"memoryUtil"`
}
