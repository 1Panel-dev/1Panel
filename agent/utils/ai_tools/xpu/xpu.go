package xpu

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
)

const xpuSMICommand = "xpu-smi"

type Client struct{}

func New() (bool, Client) {
	return cmd.Which(xpuSMICommand), Client{}
}

func (c Client) LoadInfo() (*Info, error) {
	return c.LoadInfoContext(context.Background())
}

func (c Client) LoadInfoContext(ctx context.Context) (*Info, error) {
	cmdMgr := cmd.NewCommandMgr(cmd.WithContext(ctx), cmd.WithTimeout(2*time.Second))
	data, err := cmdMgr.RunWithStdout(xpuSMICommand, "discovery", "-j")
	if err != nil {
		return nil, fmt.Errorf("calling %s failed: %w", xpuSMICommand, err)
	}
	var deviceInfo discoveryInfo
	if err := json.Unmarshal([]byte(data), &deviceInfo); err != nil {
		return nil, fmt.Errorf("deviceInfo json unmarshal failed, err: %w", err)
	}
	res := &Info{
		Type: "xpu",
	}

	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, device := range deviceInfo.DeviceList {
		wg.Add(1)
		go c.loadDeviceInfo(ctx, device, &wg, res, &mu)
	}

	wg.Wait()

	processData, err := cmdMgr.RunWithStdout(xpuSMICommand, "ps", "-j")
	if err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("xpu-smi ps: %v", err))
	} else {
		var psList DeviceUtilByProcList
		if err := json.Unmarshal([]byte(processData), &psList); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("xpu-smi ps output: %v", err))
		} else {
			for i := range res.Devices {
				res.Devices[i].ProcessStatus = "ok"
			}
			for _, ps := range psList.DeviceUtilByProcList {
				process := Process{
					PID:     ps.ProcessID,
					Command: ps.ProcessName,
				}
				if ps.SharedMemSize > 0 {
					process.SHR = fmt.Sprintf("%.1f MiB", ps.SharedMemSize/1024)
				}
				if ps.MemSize > 0 {
					process.Memory = fmt.Sprintf("%.1f MiB", ps.MemSize/1024)
				}
				for index, xpu := range res.Devices {
					if xpu.Basic.DeviceID == ps.DeviceID {
						res.Devices[index].Processes = append(res.Devices[index].Processes, process)
					}
				}
			}
		}
	}
	sort.Slice(res.Devices, func(i, j int) bool {
		return res.Devices[i].Basic.DeviceID < res.Devices[j].Basic.DeviceID
	})

	return res, nil
}

func (c Client) loadDeviceInfo(ctx context.Context, device discoveryDevice, wg *sync.WaitGroup, res *Info, mu *sync.Mutex) {
	defer wg.Done()

	xpu := Device{
		ProcessStatus: "unavailable",
		Basic: Basic{
			DrmDevice:     device.DrmDevice,
			UUID:          device.UUID,
			DeviceID:      device.DeviceID,
			DeviceName:    device.DeviceName,
			VendorName:    device.VendorName,
			PciBdfAddress: device.PciBdfAddress,
		},
	}

	var xpuData, statsData string
	var xpuErr, statsErr error

	var wgCmd sync.WaitGroup
	wgCmd.Add(2)

	cmdMgr := cmd.NewCommandMgr(cmd.WithContext(ctx), cmd.WithTimeout(2*time.Second))
	go func() {
		defer wgCmd.Done()
		xpuData, xpuErr = cmdMgr.RunWithStdout(xpuSMICommand, "discovery", "-d", strconv.Itoa(device.DeviceID), "-j")
	}()

	go func() {
		defer wgCmd.Done()
		statsData, statsErr = cmdMgr.RunWithStdout(xpuSMICommand, "stats", "-d", strconv.Itoa(device.DeviceID), "-j")
	}()

	wgCmd.Wait()

	var info discoveryDevice
	if xpuErr != nil {
		xpu.ReadError = fmt.Sprintf("xpu-smi device %d: %v", device.DeviceID, xpuErr)
	} else if err := json.Unmarshal([]byte(xpuData), &info); err != nil {
		xpu.ReadError = fmt.Sprintf("xpu-smi device %d output: %v", device.DeviceID, err)
	} else {
		if info.DrmDevice != "" {
			xpu.Basic.DrmDevice = info.DrmDevice
		}
		xpu.Basic.DriverVersion = info.DriverVersion

		bytes, err := strconv.ParseInt(string(info.MemoryPhysicalSizeByte), 10, 64)
		if err != nil {
			global.LOG.Warnf("Error parsing memory size for device %d, err: %v", device.DeviceID, err)
			xpu.Basic.Memory = string(info.MemoryPhysicalSizeByte)
		} else {
			xpu.Basic.Memory = formatMemoryBytes(bytes)
		}
		freeBytes, err := strconv.ParseInt(string(info.MemoryFreeSizeByte), 10, 64)
		if err != nil {
			xpu.Basic.FreeMemory = string(info.MemoryFreeSizeByte)
		} else {
			xpu.Basic.FreeMemory = formatMemoryBytes(freeBytes)
		}
	}
	if xpu.ReadError != "" {
		xpu.Warnings = append(xpu.Warnings, xpu.ReadError)
	}

	if statsErr != nil {
		xpu.Warnings = append(xpu.Warnings, fmt.Sprintf("xpu-smi stats %d: %v", device.DeviceID, statsErr))
	} else if err := readDeviceStats([]byte(statsData), &xpu); err != nil {
		xpu.Warnings = append(xpu.Warnings, fmt.Sprintf("xpu-smi stats %d output: %v", device.DeviceID, err))
	}

	mu.Lock()
	if res.DriverVersion == "" {
		res.DriverVersion = xpu.Basic.DriverVersion
	}
	res.Devices = append(res.Devices, xpu)
	mu.Unlock()
}

func readDeviceStats(data []byte, device *Device) error {
	var stats DeviceStats
	if err := json.Unmarshal(data, &stats); err != nil {
		return err
	}
	if stats.DeviceIndex != nil && stats.DeviceLevel == nil && stats.TileLevel == nil {
		metricsByTile := make(map[int][]DeviceLevelMetric)
		for _, metric := range []struct {
			raw  json.RawMessage
			name string
		}{
			{stats.Power["gpu_power_w"], "XPUM_STATS_POWER"},
			{stats.Frequency["gpu_frequency_mhz"], "XPUM_STATS_GPU_FREQUENCY"},
			{stats.Frequency["media_frequency_mhz"], "XPUM_STATS_MEDIA_ENGINE_FREQUENCY"},
			{stats.Temperature["gpu_core_celsius"], "XPUM_STATS_GPU_CORE_TEMPERATURE"},
			{stats.Temperature["memory_celsius"], "XPUM_STATS_MEMORY_TEMPERATURE"},
			{stats.Memory["used_mib"], "XPUM_STATS_MEMORY_USED"},
			{stats.Memory["util_percent"], "XPUM_STATS_MEMORY_UTILIZATION"},
			{stats.Memory["bandwidth_percent"], "XPUM_STATS_MEMORY_BANDWIDTH_UTILIZATION"},
			{stats.Utilization["gpu_percent"], "XPUM_STATS_GPU_UTILIZATION"},
			{stats.Utilization["compute_percent"], "XPUM_STATS_ENGINE_GROUP_COMPUTE_ALL_UTILIZATION"},
			{stats.Utilization["media_percent"], "XPUM_STATS_ENGINE_GROUP_MEDIA_ALL_UTILIZATION"},
			{stats.Utilization["copy_percent"], "XPUM_STATS_ENGINE_GROUP_COPY_ALL_UTILIZATION"},
		} {
			if len(metric.raw) == 0 || metric.raw[0] != '{' {
				continue
			}
			var samples map[string]json.RawMessage
			if err := json.Unmarshal(metric.raw, &samples); err != nil {
				return err
			}
			for key, raw := range samples {
				suffix, ok := strings.CutPrefix(key, "tile_")
				id, err := strconv.Atoi(suffix)
				if !ok || err != nil || id < 0 {
					continue
				}
				var sample struct {
					Current *float64 `json:"current"`
				}
				switch raw[0] {
				case '{':
					err = json.Unmarshal(raw, &sample)
				case '"', 'n':
					continue
				default:
					err = json.Unmarshal(raw, &sample.Current)
				}
				if err != nil {
					return fmt.Errorf("%s %s: %w", metric.name, key, err)
				}
				metricsByTile[id] = append(metricsByTile[id], DeviceLevelMetric{MetricsType: metric.name, Value: sample.Current})
			}
		}
		for id, metrics := range metricsByTile {
			stats.TileLevel = append(stats.TileLevel, TileMetrics{TileID: id, DataList: metrics})
			if len(metricsByTile) == 1 {
				stats.DeviceLevel = metrics
			}
		}
		sort.Slice(stats.TileLevel, func(i, j int) bool { return stats.TileLevel[i].TileID < stats.TileLevel[j].TileID })
	}
	loadStats(&device.Stats, stats.DeviceLevel)
	for _, tile := range stats.TileLevel {
		item := TileStats{TileID: tile.TileID}
		loadStats(&item.Stats, tile.DataList)
		device.Tiles = append(device.Tiles, item)
	}
	return nil
}

func loadStats(stats *Stats, metrics []DeviceLevelMetric) {
	for _, stat := range metrics {
		if stat.Value == nil || math.IsNaN(*stat.Value) || math.IsInf(*stat.Value, 0) {
			continue
		}
		value := *stat.Value
		if value < 0 && stat.MetricsType != "XPUM_STATS_GPU_CORE_TEMPERATURE" && stat.MetricsType != "XPUM_STATS_MEMORY_TEMPERATURE" {
			continue
		}
		switch stat.MetricsType {
		case "XPUM_STATS_MEMORY_TEMPERATURE":
			stats.MemoryTemperature = fmt.Sprintf("%.1f°C", value)
		case "XPUM_STATS_ENGINE_GROUP_COMPUTE_ALL_UTILIZATION":
			stats.ComputeUtil = fmt.Sprintf("%.1f%%", value)
		case "XPUM_STATS_ENGINE_GROUP_MEDIA_ALL_UTILIZATION":
			stats.MediaUtil = fmt.Sprintf("%.1f%%", value)
		case "XPUM_STATS_ENGINE_GROUP_COPY_ALL_UTILIZATION":
			stats.CopyUtil = fmt.Sprintf("%.1f%%", value)
		case "XPUM_STATS_MEDIA_ENGINE_FREQUENCY":
			stats.MediaFrequency = fmt.Sprintf("%.1fMHz", value)
		case "XPUM_STATS_POWER":
			stats.Power = fmt.Sprintf("%.1fW", value)
		case "XPUM_STATS_GPU_UTILIZATION":
			stats.GPUUtil = fmt.Sprintf("%.1f%%", value)
		case "XPUM_STATS_GPU_FREQUENCY":
			stats.Frequency = fmt.Sprintf("%.1fMHz", value)
		case "XPUM_STATS_GPU_CORE_TEMPERATURE":
			stats.Temperature = fmt.Sprintf("%.1f°C", value)
		case "XPUM_STATS_MEMORY_USED":
			stats.MemoryUsed = fmt.Sprintf("%.1f MiB", value)
		case "XPUM_STATS_MEMORY_UTILIZATION":
			stats.MemoryUtil = fmt.Sprintf("%.1f%%", value)
		case "XPUM_STATS_MEMORY_BANDWIDTH", "XPUM_STATS_MEMORY_BANDWIDTH_UTILIZATION":
			stats.MemoryBandwidthUtil = fmt.Sprintf("%.1f%%", value)
		}
	}
}

func formatMemoryBytes(bytes int64) string {
	return fmt.Sprintf("%.1f MiB", float64(bytes)/(1024*1024))
}
