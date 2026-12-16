package mcpruntime

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/containerd/errdefs"
	"github.com/distribution/reference"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/go-connections/nat"
)

const (
	panelNetwork = "1panel-network"
	bridgePort   = nat.Port("8000/tcp")
)

func (m metadata) supportsBridge() bool {
	return m.PanelBridge
}

func (m metadata) validateRelease(ref string) error {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return err
	}
	tagged, ok := named.(reference.Tagged)
	if !ok || named.Name() != "docker.io/"+ImageRepository {
		return nil
	}
	tag := tagged.Tag()
	if !strings.HasPrefix(tag, "v") || strings.Contains(tag, "-") || !semanticVersion.MatchString(tag) {
		return nil
	}
	if tag != "v"+strings.TrimPrefix(m.AdapterVersion, "v") {
		return errors.New("MCP image does not match the selected release")
	}
	return nil
}

func targetNetwork(current *container.InspectResponse, req Request, meta metadata) container.NetworkMode {
	if req.Operation != "install" && current != nil && current.Image == req.ImageID && current.HostConfig != nil {
		return runtimeNetwork(current)
	}
	if meta.supportsBridge() {
		return panelNetwork
	}
	return "host"
}

func runtimeNetwork(info *container.InspectResponse) container.NetworkMode {
	mode := info.HostConfig.NetworkMode
	// Docker can retain the original mode after a network disconnect/connect.
	if mode != "" && mode.IsUserDefined() && info.NetworkSettings != nil && len(info.NetworkSettings.Networks) == 1 {
		for name := range info.NetworkSettings.Networks {
			if attached := container.NetworkMode(name); attached.IsUserDefined() {
				return attached
			}
		}
	}
	return mode
}

func ensureBridgeNetwork(ctx context.Context, cli DockerClient, mode container.NetworkMode) error {
	if mode == "" || (!mode.IsBridge() && !mode.IsUserDefined()) {
		return errors.New("MCP container has an incompatible network mode")
	}
	info, err := cli.NetworkInspect(ctx, string(mode), network.InspectOptions{})
	if mode == panelNetwork && errdefs.IsNotFound(err) {
		_, err = cli.NetworkCreate(ctx, panelNetwork, docker.BridgeNetworkOptions())
		if err != nil && !errdefs.IsConflict(err) {
			return errors.New("MCP could not create 1panel-network")
		}
		// Another install may have created the network concurrently.
		info, err = cli.NetworkInspect(ctx, panelNetwork, network.InspectOptions{})
	}
	if err != nil || info.Name != string(mode) || info.Driver != "bridge" {
		return errors.New("MCP requires an available bridge network")
	}
	return nil
}

func bridgeBindings(port int) nat.PortMap {
	return nat.PortMap{bridgePort: {{HostIP: "127.0.0.1", HostPort: strconv.Itoa(port)}}}
}

func matchesNetwork(info *container.InspectResponse, port int, meta metadata) bool {
	host := info.HostConfig
	if info.Config.NetworkDisabled || host.PublishAllPorts {
		return false
	}
	mode := runtimeNetwork(info)
	switch {
	case mode.IsHost():
		return len(host.PortBindings) == 0
	case mode.IsBridge(), mode.IsUserDefined():
		if !meta.supportsBridge() || !reflect.DeepEqual(host.PortBindings, bridgeBindings(port)) {
			return false
		}
		if _, ok := info.Config.ExposedPorts[bridgePort]; !ok || len(info.Config.ExposedPorts) != 1 {
			return false
		}
		// Stopped containers may have no active port allocations.
		settings := info.NetworkSettings
		if settings == nil || len(settings.Networks) == 0 {
			return !isRunning(info)
		}
		return len(settings.Networks) == 1 && settings.Networks[string(mode)] != nil &&
			(!isRunning(info) || reflect.DeepEqual(settings.Ports, host.PortBindings))
	default:
		return false
	}
}
