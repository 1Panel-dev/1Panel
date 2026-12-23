package gpu

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
)

const hygonSMICommand = "hy-smi"

type hygonSMI struct{}

func (hygonSMI) LoadInfo(ctx context.Context) (*Info, error) {
	var memoryData string
	var memoryErr error
	var wg sync.WaitGroup
	wg.Go(func() {
		mgr := cmd.NewCommandMgr(cmd.WithContext(ctx), cmd.WithTimeout(3*time.Second))
		memoryData, memoryErr = mgr.RunWithStdout(hygonSMICommand, "--showmeminfo", "vram", "--json")
	})
	mgr := cmd.NewCommandMgr(cmd.WithContext(ctx), cmd.WithTimeout(10*time.Second))
	data, err := mgr.RunWithStdout(hygonSMICommand, "-a")
	wg.Wait()
	if err != nil {
		return nil, fmt.Errorf("calling hy-smi -a failed: %w", err)
	}
	info, err := parseHygonSMI(data)
	if err != nil || memoryErr != nil {
		return info, err
	}
	var cards map[string]json.RawMessage
	if err := json.Unmarshal([]byte(memoryData), &cards); err != nil {
		return info, nil
	}
	for i := range info.Devices {
		device := &info.Devices[i]
		var vram struct {
			Total json.Number `json:"vram Total Memory (MiB)"`
			Used  json.Number `json:"vram Total Used Memory (MiB)"`
		}
		if err := json.Unmarshal(cards[fmt.Sprintf("card%d", device.Index)], &vram); err != nil {
			continue
		}
		total, totalErr := vram.Total.Float64()
		used, usedErr := vram.Used.Float64()
		if totalErr != nil || usedErr != nil || total <= 0 || used < 0 || used > total {
			continue
		}
		device.MemTotal = strconv.FormatFloat(total, 'f', -1, 64) + " MiB"
		device.MemUsed = strconv.FormatFloat(used, 'f', -1, 64) + " MiB"
	}
	return info, nil
}

func parseHygonSMI(data string) (*Info, error) {
	info := &Info{Type: "hygon"}
	devices := make(map[uint]*Device)
	for line := range strings.SplitSeq(data, "\n") {
		line = strings.TrimSpace(line)
		if version, ok := strings.CutPrefix(line, "Driver Version:"); ok {
			info.DriverVersion = strings.TrimSpace(version)
			continue
		}
		row, ok := strings.CutPrefix(line, "HCU[")
		if !ok {
			continue
		}
		id, row, ok := strings.Cut(row, "]")
		index, err := strconv.ParseUint(id, 10, 32)
		if !ok || err != nil {
			continue
		}
		_, row, _ = strings.Cut(row, ":")
		key, value, ok := strings.Cut(row, ":")
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if !ok || value == "" || strings.EqualFold(value, "N/A") {
			continue
		}
		device := devices[uint(index)]
		if device == nil {
			device = &Device{Type: info.Type, Index: uint(index), ProcessStatus: "unavailable"}
			devices[device.Index] = device
		}
		switch key {
		case "Card Series":
			device.ProductName = "Hygon " + value
		case "PCI Bus":
			bus, _, _ := strings.Cut(value, "-->")
			device.BusID = strings.TrimSpace(bus)
		case "HCU use (%)":
			device.GPUUtil = hygonMetric(value, "%")
		case "HCU memory use (%)":
			device.MemoryUtil = hygonMetric(value, "%")
		case "Temperature (Sensor core) (C)":
			device.Temperature = hygonMetric(value, "°C")
		case "Temperature (Sensor edge) (C)":
			if device.Temperature == "" {
				device.Temperature = hygonMetric(value, "°C")
			}
		case "Temperature (Sensor mem) (C)":
			device.MemoryTemperature = hygonMetric(value, "°C")
		case "Temperature (Sensor junction) (C)":
			device.HotspotTemperature = hygonMetric(value, "°C")
		case "Average Graphics Package Power (W)":
			device.PowerDraw = hygonMetric(value, "W")
		case "Max Graphics Package Power (W)":
			device.PowerLimit = hygonMetric(value, "W")
			device.MaxPowerLimit = device.PowerLimit
		case "Performance Level":
			device.PerformanceState = value
		case "sclk clock level", "mclk clock level":
			_, clock, ok := strings.Cut(value, "(")
			if !ok {
				continue
			}
			frequency := hygonMetric(strings.TrimSuffix(strings.ToLower(clock), "mhz)"), "MHz")
			if key == "sclk clock level" {
				device.Frequency = frequency
			} else {
				device.MemoryFrequency = frequency
			}
		}
	}
	if _, processes, ok := strings.Cut(data, "PIDs for KFD processes:"); ok {
		body, _, complete := strings.Cut(processes, "====")
		if complete {
			applyHygonProcesses(devices, body)
		}
	}
	for _, device := range devices {
		if device.ProductName == "" && device.BusID == "" && device.GPUUtil == "" && device.MemoryUtil == "" {
			continue
		}
		if device.ProductName == "" {
			device.ProductName = "Hygon DCU"
		}
		device.DriverVersion = info.DriverVersion
		info.Devices = append(info.Devices, *device)
	}
	if len(info.Devices) == 0 {
		return nil, fmt.Errorf("hy-smi -a returned no readable HCU devices")
	}
	sort.Slice(info.Devices, func(i, j int) bool { return info.Devices[i].Index < info.Devices[j].Index })
	return info, nil
}

func hygonMetric(value, unit string) string {
	value = strings.TrimSpace(value)
	number, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || (number < 0 && unit != "°C") || (unit == "%" && number > 100) {
		return ""
	}
	return value + " " + unit
}

func applyHygonProcesses(devices map[uint]*Device, data string) {
	blocks := strings.Split(data, "\nPID:")
	prefix := strings.TrimSpace(blocks[0])
	complete := prefix == "" || (len(blocks) == 1 && prefix == "No running processes found")
	for _, device := range devices {
		device.ProcessStatus = "ok"
	}
	for _, block := range blocks[1:] {
		pid, fields, ok := strings.Cut(block, "\n")
		pid = strings.TrimSpace(pid)
		if !ok {
			complete = false
			continue
		}
		var indexList string
		var hasIndex bool
		var memory string
		for line := range strings.SplitSeq(fields, "\n") {
			key, value, found := strings.Cut(strings.TrimSpace(line), ":")
			switch key {
			case "HCU Index":
				hasIndex = found
				indexList = strings.TrimSpace(value)
			case "VRAM USED(MiB)":
				memory = hygonMetric(value, "MiB")
			}
		}
		if !hasIndex || strings.HasPrefix(indexList, "[") != strings.HasSuffix(indexList, "]") {
			complete = false
			continue
		}
		if indexList == "" || indexList == "[]" {
			continue
		}
		indexes := strings.Split(strings.Trim(indexList, "[]"), ",")
		if len(indexes) > 1 {
			memory = ""
		}
		n, pidErr := strconv.ParseUint(pid, 10, 32)
		var name []byte
		if pidErr == nil && n > 0 {
			name, _ = os.ReadFile("/proc/" + pid + "/comm")
		}
		for _, id := range indexes {
			index, err := strconv.ParseUint(strings.Trim(id, " '\"\t"), 10, 32)
			device := devices[uint(index)]
			if err != nil || device == nil {
				complete = false
				continue
			}
			if pidErr != nil || n == 0 {
				device.ProcessStatus = "unavailable"
				continue
			}
			device.Processes = append(device.Processes, Process{
				PID:         pid,
				Type:        "HCU",
				ProcessName: strings.TrimSpace(string(name)),
				UsedMemory:  memory,
			})
		}
	}
	if !complete {
		for _, device := range devices {
			device.ProcessStatus = "unavailable"
		}
	}
}
