package service

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/1Panel-dev/1Panel/agent/utils/re"
	"github.com/docker/docker/api/types/container"
)

// Device discovery runs on the agent, not on a remote Docker host.
func LoadContainerGPUDevices() (dto.ContainerGPUDevices, error) {
	cli, err := docker.NewDockerClient()
	if err != nil {
		return dto.ContainerGPUDevices{}, err
	}
	defer cli.Close()
	if cli.DaemonHost() != docker.DefaultSocket {
		return dto.ContainerGPUDevices{Unsupported: true}, nil
	}
	result := dto.ContainerGPUDevices{ModelGPUDevices: LoadModelGPUDevices()}
	result.Devices = slices.DeleteFunc(result.Devices, func(d dto.ModelGPUDevice) bool { return d.Type != "nvidia" })
	result.Detected = len(result.Devices) > 0
	if !result.Detected {
		hardware, err := detectGPUHardware("/sys/bus/pci/devices")
		if err != nil {
			return result, err
		}
		result.Detected = hardware["nvidia"] > 0
	}
	return result, nil
}

// Only edit requests that the form can represent without losing options.
func readContainerGPU(requests []container.DeviceRequest) (*dto.ModelGPUConfig, int, error) {
	var gpu *dto.ModelGPUConfig
	index := -1
	for i, r := range requests {
		if r.Driver != "nvidia" && !(r.Driver == "" && slices.ContainsFunc(r.Capabilities, func(c []string) bool { return slices.Contains(c, "gpu") })) {
			continue
		}
		if gpu != nil || len(r.Options) != 0 || len(r.Capabilities) != 1 {
			return nil, -1, fmt.Errorf("custom GPU device requests cannot be edited")
		}
		gpu = &dto.ModelGPUConfig{Enabled: true, Mode: "count", Count: r.Count, DeviceIDs: []string{}, Capabilities: r.Capabilities[0]}
		if r.Count == -1 {
			gpu.Mode, gpu.Count = "all", 0
		} else if len(r.DeviceIDs) > 0 {
			gpu.Mode = "devices"
		}
		for _, id := range r.DeviceIDs {
			gpu.DeviceIDs = append(gpu.DeviceIDs, "nvidia:"+id)
		}
		if err := validateModelGPU(gpu, "nvidia"); err != nil {
			return nil, -1, err
		}
		index = i
	}
	return gpu, index, nil
}

func applyContainerGPU(host *container.HostConfig, gpu *dto.ModelGPUConfig, daemon string) error {
	if gpu == nil {
		return nil
	}
	if daemon != docker.DefaultSocket {
		return fmt.Errorf("GPU discovery requires the local default Docker socket")
	}
	_, index, err := readContainerGPU(host.DeviceRequests)
	if err != nil {
		return err
	}
	requests := slices.Clone(host.DeviceRequests)
	if !gpu.Enabled {
		if index >= 0 {
			host.DeviceRequests = slices.Delete(requests, index, index+1)
		}
		return nil
	}
	if err := validateModelGPU(gpu, "nvidia"); err != nil {
		return err
	}
	// Recheck only the requested host's NVIDIA inventory before replacing a container.
	output, err := cmd.NewCommandMgr(cmd.WithTimeout(5*time.Second)).RunWithStdout("nvidia-smi", "--query-gpu=index,uuid", "--format=csv,noheader,nounits")
	if err != nil {
		return fmt.Errorf("query NVIDIA GPU devices: %w", err)
	}
	request, err := containerGPURequest(gpu, output)
	if err != nil {
		return err
	}
	if index >= 0 {
		requests[index] = request
	} else {
		requests = append(requests, request)
	}
	host.DeviceRequests = requests
	return nil
}

func containerGPURequest(gpu *dto.ModelGPUConfig, inventory string) (container.DeviceRequest, error) {
	request := container.DeviceRequest{Driver: "nvidia", Capabilities: [][]string{gpu.Capabilities}}
	ids := make(map[string]string)
	available := 0
	for line := range strings.SplitSeq(inventory, "\n") {
		index, uuid, ok := strings.Cut(line, ",")
		uuid = strings.TrimSpace(uuid)
		number, err := strconv.ParseUint(strings.TrimSpace(index), 10, 32)
		if !ok || err != nil || !re.GetRegex(re.NvidiaGPUUUIDPattern).MatchString(uuid) {
			continue
		}
		ids[strconv.FormatUint(number, 10)], ids[uuid] = uuid, uuid
		available++
	}
	if available == 0 || gpu.Count > available {
		return request, fmt.Errorf("available NVIDIA GPUs: %d", available)
	}
	switch gpu.Mode {
	case "all":
		request.Count = -1
	case "count":
		request.Count = gpu.Count
	default:
		for _, id := range gpu.DeviceIDs {
			uuid := ids[strings.TrimPrefix(id, "nvidia:")]
			if uuid == "" || slices.Contains(request.DeviceIDs, uuid) {
				return request, fmt.Errorf("unavailable or duplicate NVIDIA GPU: %s", id)
			}
			request.DeviceIDs = append(request.DeviceIDs, uuid)
		}
	}
	return request, nil
}
