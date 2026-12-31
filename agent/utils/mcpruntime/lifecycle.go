package mcpruntime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/go-connections/nat"
)

func (c *Controller) pullImage(ctx context.Context, cli DockerClient, req Request, progress func(PullProgress) error) error {
	if err := reportPullProgress(ctx, progress, PullProgress{Status: "checking_image"}); err != nil {
		return err
	}
	_, err := cli.ImageInspect(ctx, req.Image)
	if err != nil && !errdefs.IsNotFound(err) {
		return errors.New("MCP Docker image inspection failed")
	}
	if errdefs.IsNotFound(err) {
		if err = reportPullProgress(ctx, progress, PullProgress{Status: "pulling"}); err != nil {
			return err
		}
		options := image.PullOptions{}
		if auth, ok := c.registryAuth(req.Image); ok {
			options.RegistryAuth = auth
		}
		reader, pullErr := cli.ImagePull(ctx, req.Image, options)
		if pullErr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errdefs.IsUnauthorized(pullErr) || errdefs.IsPermissionDenied(pullErr) {
				return errors.New("MCP Docker image registry authentication failed")
			}
			return errors.New("MCP Docker image download failed")
		}
		closeReader := sync.OnceFunc(func() { _ = reader.Close() })
		defer closeReader()
		stopClose := context.AfterFunc(ctx, closeReader)
		defer stopClose()
		limited := &io.LimitedReader{R: reader, N: (16 << 20) + 1}
		decoder := json.NewDecoder(limited)
		for {
			var message struct {
				Status         string `json:"status"`
				ID             string `json:"id"`
				ProgressDetail struct {
					Current int64 `json:"current"`
					Total   int64 `json:"total"`
				} `json:"progressDetail"`
				Error       string `json:"error"`
				ErrorDetail *struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"errorDetail"`
			}
			err = decoder.Decode(&message)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if limited.N == 0 {
				return errors.New("MCP Docker image download progress exceeds permitted size")
			}
			if err == io.EOF {
				break
			} else if err != nil {
				return errors.New("MCP Docker image download was interrupted")
			}
			if message.Error != "" || message.ErrorDetail != nil {
				if message.ErrorDetail != nil && (message.ErrorDetail.Code == 401 || message.ErrorDetail.Code == 403) {
					return errors.New("MCP Docker image registry authentication failed")
				}
				return errors.New("MCP Docker image download failed")
			}
			if normalized, ok := normalizePullProgress(message.Status, message.ID, message.ProgressDetail.Current, message.ProgressDetail.Total); ok {
				if err = reportPullProgress(ctx, progress, normalized); err != nil {
					return err
				}
			}
		}
	} else if err = reportPullProgress(ctx, progress, PullProgress{Status: "local_image"}); err != nil {
		return err
	}
	if err = reportPullProgress(ctx, progress, PullProgress{Status: "verifying_image"}); err != nil {
		return err
	}
	img, err := c.resolve(ctx, cli, req.Image)
	if err != nil {
		return err
	}
	verified, err := c.verify(ctx, cli, img.ID)
	if err != nil {
		return err
	}
	if err = verified.metadata.validateRelease(req.Image); err != nil {
		return err
	}
	return reportPullProgress(ctx, progress, PullProgress{Status: "verified_image"})
}

func (c *Controller) installRuntime(ctx context.Context, cli DockerClient, req Request) (*CleanupReference, error) {
	before, err := c.owned(ctx, cli, ContainerName)
	if err != nil {
		return nil, err
	}
	wasRunning := isRunning(before)
	activate := req
	activate.Enabled = true
	activate.Restart = true
	if err = c.apply(ctx, cli, activate); err != nil {
		return nil, err
	}
	if req.Enabled {
		return c.installationCleanup(ctx, cli, before)
	}
	current, err := c.owned(ctx, cli, ContainerName)
	if err == nil && current == nil {
		err = errors.New("installed MCP container is unavailable")
	}
	if err == nil && current != nil {
		err = stopContainer(ctx, cli, current.ID)
	}
	if err == nil {
		return c.installationCleanup(ctx, cli, before)
	}
	rollbackCtx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	var restoreErr error
	if before != nil {
		port, parseErr := strconv.Atoi(before.Config.Labels[portLabel])
		old := Request{Operation: "rollback", Image: before.Config.Labels[imageLabel], ImageID: before.Image, Port: port, Enabled: wasRunning}
		if parseErr != nil || ValidateImage(old.Image) != nil {
			restoreErr = errors.New("old MCP runtime configuration is invalid")
		}
		if restoreErr == nil {
			restoreErr = c.rollback(rollbackCtx, cli, old)
		}
	} else if current != nil {
		restoreErr = cli.ContainerRemove(rollbackCtx, current.ID, container.RemoveOptions{Force: true})
	}
	return nil, errors.Join(errors.New("installed MCP container could not be left stopped"), restoreErr)
}

func runtimeConfig(id string, req Request, version string, mode container.NetworkMode) (*container.Config, *container.HostConfig) {
	args := []string{"--mode=panel", "--listen=127.0.0.1:" + strconv.Itoa(req.Port), "--panel-socket=" + CoreSocket}
	if !mode.IsHost() {
		args = []string{"--mode=panel", "--panel-bridge", "--listen=0.0.0.0:8000", "--panel-socket=" + CoreSocket}
	}
	config, host := safeConfig(id, args)
	config.NetworkDisabled = false
	config.Labels[imageLabel] = req.Image
	config.Labels[portLabel] = strconv.Itoa(req.Port)
	config.Labels[versionLabel] = version
	host.NetworkMode = mode
	if !mode.IsHost() {
		config.ExposedPorts = nat.PortSet{bridgePort: {}}
		host.PortBindings = bridgeBindings(req.Port)
	}
	host.RestartPolicy = container.RestartPolicy{Name: container.RestartPolicyUnlessStopped}
	host.Mounts = []mount.Mount{{Type: mount.TypeBind, Source: SocketDirectory, Target: SocketDirectory, ReadOnly: true, BindOptions: &mount.BindOptions{Propagation: mount.PropagationRPrivate}}}
	host.LogConfig.Config = map[string]string{"max-size": "1m", "max-file": "3"}
	return config, host
}

func matchesRuntime(info *container.InspectResponse, id string, req Request, meta metadata) bool {
	if info == nil || info.ContainerJSONBase == nil || info.Config == nil || info.HostConfig == nil || info.Image != id {
		return false
	}
	if !matchesNetwork(info, req.Port, meta) {
		return false
	}
	wantConfig, wantHost := runtimeConfig(id, req, meta.AdapterVersion, info.HostConfig.NetworkMode)
	cfg, host := info.Config, info.HostConfig
	if cfg.Labels[versionLabel] != meta.AdapterVersion || cfg.Labels[imageLabel] != req.Image || cfg.Labels[portLabel] != strconv.Itoa(req.Port) || cfg.User != wantConfig.User || cfg.Tty || !reflect.DeepEqual(cfg.Entrypoint, wantConfig.Entrypoint) || !reflect.DeepEqual(cfg.Cmd, wantConfig.Cmd) {
		return false
	}
	if host.Privileged || !host.ReadonlyRootfs || !reflect.DeepEqual(host.CapDrop, wantHost.CapDrop) || len(host.CapAdd) != 0 || !reflect.DeepEqual(host.SecurityOpt, wantHost.SecurityOpt) || len(host.Binds) != 0 || len(host.VolumesFrom) != 0 || len(host.Devices) != 0 || len(host.DeviceRequests) != 0 || len(host.Mounts) != 1 {
		return false
	}
	m := host.Mounts[0]
	if m.Type != mount.TypeBind || m.Source != SocketDirectory || m.Target != SocketDirectory || !m.ReadOnly {
		return false
	}
	if host.PidMode != "" || host.UsernsMode != "" || host.UTSMode != "" || (host.IpcMode != "" && host.IpcMode != "private") || host.Resources.Memory != wantHost.Memory || host.Resources.MemorySwap != wantHost.MemorySwap || host.Resources.NanoCPUs != wantHost.NanoCPUs || host.Resources.PidsLimit == nil || *host.Resources.PidsLimit != *wantHost.PidsLimit {
		return false
	}
	return host.RestartPolicy.Name == container.RestartPolicyUnlessStopped
}

func matchesRuntimeWithCapabilities(ctx context.Context, cli DockerClient, info *container.InspectResponse, id string, req Request, meta metadata) bool {
	if info != nil && info.ContainerJSONBase != nil && info.HostConfig != nil && info.Image == id {
		mode := runtimeNetwork(info)
		if mode != panelNetwork && !mode.IsHost() && ensureBridgeNetwork(ctx, cli, mode) != nil {
			return false
		}
	}
	if matchesRuntime(info, id, req, meta) {
		return true
	}
	if info == nil || info.ContainerJSONBase == nil || info.HostConfig == nil || info.HostConfig.MemorySwap != -1 {
		return false
	}
	adjusted := *info
	base := *info.ContainerJSONBase
	host := *info.HostConfig
	_, wantHost := runtimeConfig(id, req, meta.AdapterVersion, host.NetworkMode)
	host.MemorySwap = wantHost.MemorySwap
	base.HostConfig = &host
	adjusted.ContainerJSONBase = &base
	if !matchesRuntime(&adjusted, id, req, meta) {
		return false
	}
	daemon, err := cli.Info(ctx)
	return err == nil && !daemon.SwapLimit
}

func stopContainer(ctx context.Context, cli DockerClient, id string) error {
	seconds := 10
	if err := cli.ContainerStop(ctx, id, container.StopOptions{Timeout: &seconds}); err != nil && !errdefs.IsNotModified(err) {
		return errors.New("MCP container could not be stopped")
	}
	return nil
}

func (c *Controller) apply(ctx context.Context, cli DockerClient, req Request) error {
	current, err := c.owned(ctx, cli, ContainerName)
	if err != nil {
		return err
	}
	if !req.Enabled {
		if current == nil || !isRunning(current) {
			return nil
		}
		return stopContainer(ctx, cli, current.ID)
	}
	if err = c.checkDirectory(); err != nil {
		return err
	}
	var img image.InspectResponse
	if req.Operation == "install" {
		img, err = c.resolve(ctx, cli, req.Image)
	} else {
		img, err = c.resolveActiveImage(ctx, cli, req.Image, current)
	}
	if err != nil {
		return err
	}
	if !digestPattern.MatchString(req.ImageID) || img.ID != req.ImageID {
		return errors.New("MCP image identity changed after catalog validation; retry the operation")
	}
	verified, err := c.verify(ctx, cli, img.ID)
	if err != nil {
		return err
	}
	if req.Operation == "install" {
		if err = verified.metadata.validateRelease(req.Image); err != nil {
			return err
		}
	}
	mode := targetNetwork(current, req, verified.metadata)
	if matchesRuntimeWithCapabilities(ctx, cli, current, img.ID, req, verified.metadata) && runtimeNetwork(current) == mode {
		wasRunning := isRunning(current)
		if wasRunning && !req.Restart {
			return c.waitHealthy(ctx, cli, current.ID, req, verified.metadata)
		}
		if wasRunning {
			if err = stopContainer(ctx, cli, current.ID); err != nil {
				return err
			}
		}
		if err = cli.ContainerStart(ctx, current.ID, container.StartOptions{}); err == nil {
			err = c.waitHealthy(ctx, cli, current.ID, req, verified.metadata)
		}
		if err == nil {
			return nil
		}
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		stopErr := stopContainer(rollbackCtx, cli, current.ID)
		if wasRunning {
			stopErr = errors.Join(stopErr, cli.ContainerStart(rollbackCtx, current.ID, container.StartOptions{}))
		}
		return errors.Join(errors.New("MCP container failed to start or become healthy"), stopErr)
	}
	previous, err := c.owned(ctx, cli, previousName)
	if err != nil {
		return err
	}
	if isRunning(previous) {
		return errors.New("MCP previous container is unexpectedly running; resolve its state before upgrading")
	}
	canRestore := matchesRuntimeWithCapabilities(ctx, cli, previous, img.ID, req, verified.metadata)
	// A previous Agent may have stopped after renaming the host container.
	// Recover its exact configuration before considering a new runtime.
	if canRestore && req.Operation != "install" && (current == nil || current.Image != img.ID) {
		mode = runtimeNetwork(previous)
	}
	if !mode.IsHost() {
		if !verified.metadata.supportsBridge() {
			return errors.New("MCP container has an incompatible network mode")
		}
		if err = ensureBridgeNetwork(ctx, cli, mode); err != nil {
			return err
		}
	}
	if canRestore && runtimeNetwork(previous) == mode {
		return c.restorePrevious(ctx, cli, current, previous, req, verified.metadata)
	}
	if previous != nil {
		if err = cli.ContainerRemove(ctx, previous.ID, container.RemoveOptions{}); err != nil {
			return errors.New("MCP previous container could not be removed")
		}
	}
	wasRunning := isRunning(current)
	if current != nil {
		if wasRunning {
			if err = stopContainer(ctx, cli, current.ID); err != nil {
				return err
			}
		}
		if err = cli.ContainerRename(ctx, current.ID, previousName); err != nil {
			if wasRunning {
				rollbackCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				err = errors.Join(err, cli.ContainerStart(rollbackCtx, current.ID, container.StartOptions{}))
			}
			return errors.Join(errors.New("MCP old container could not be retained for rollback"), err)
		}
	}
	config, host := runtimeConfig(img.ID, req, verified.metadata.AdapterVersion, mode)
	created, err := cli.ContainerCreate(ctx, config, host, nil, nil, ContainerName)
	if err == nil {
		err = cli.ContainerStart(ctx, created.ID, container.StartOptions{})
	}
	if err == nil {
		err = c.waitHealthy(ctx, cli, created.ID, req, verified.metadata)
	}
	if err == nil {
		return nil
	}
	rollbackCtx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	var rollbackErr error
	if created.ID != "" {
		rollbackErr = cli.ContainerRemove(rollbackCtx, created.ID, container.RemoveOptions{Force: true})
	}
	if current != nil && rollbackErr == nil {
		rollbackErr = cli.ContainerRename(rollbackCtx, current.ID, ContainerName)
		if rollbackErr == nil && wasRunning {
			rollbackErr = cli.ContainerStart(rollbackCtx, current.ID, container.StartOptions{})
		}
	}
	return errors.Join(errors.New("MCP replacement failed to start or become healthy; previous container restored where possible"), rollbackErr)
}

func (c *Controller) restorePrevious(ctx context.Context, cli DockerClient, current, previous *container.InspectResponse, req Request, meta metadata) error {
	wasRunning := isRunning(current)
	if wasRunning {
		if err := stopContainer(ctx, cli, current.ID); err != nil {
			return err
		}
	}
	temporary := ContainerName + "-rollback-" + strings.TrimPrefix(previous.ID, "sha256:")[:min(12, len(strings.TrimPrefix(previous.ID, "sha256:")))]
	if current != nil {
		if err := cli.ContainerRename(ctx, current.ID, temporary); err != nil {
			rollbackCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if wasRunning {
				err = errors.Join(err, cli.ContainerStart(rollbackCtx, current.ID, container.StartOptions{}))
			}
			return errors.Join(errors.New("MCP current container could not be retained for rollback"), err)
		}
	}
	if err := cli.ContainerRename(ctx, previous.ID, ContainerName); err != nil {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var restoreErr error
		if current != nil {
			restoreErr = cli.ContainerRename(rollbackCtx, current.ID, ContainerName)
			if restoreErr == nil && wasRunning {
				restoreErr = cli.ContainerStart(rollbackCtx, current.ID, container.StartOptions{})
			}
		}
		return errors.Join(errors.New("MCP previous container could not be restored"), restoreErr)
	}
	var err error
	if req.Enabled {
		err = cli.ContainerStart(ctx, previous.ID, container.StartOptions{})
		if err == nil {
			err = c.waitHealthy(ctx, cli, previous.ID, req, meta)
		}
	}
	if err == nil {
		if current != nil {
			err = cli.ContainerRename(ctx, current.ID, previousName)
		}
		if err == nil {
			return nil
		}
	}
	rollbackCtx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	rollbackErr := stopContainer(rollbackCtx, cli, previous.ID)
	rollbackErr = errors.Join(rollbackErr, cli.ContainerRename(rollbackCtx, previous.ID, previousName))
	if current != nil && rollbackErr == nil {
		rollbackErr = cli.ContainerRename(rollbackCtx, current.ID, ContainerName)
		if rollbackErr == nil && wasRunning {
			rollbackErr = cli.ContainerStart(rollbackCtx, current.ID, container.StartOptions{})
		}
	}
	return errors.Join(errors.New("MCP previous container failed its health check"), rollbackErr)
}

func (c *Controller) rollback(ctx context.Context, cli DockerClient, req Request) error {
	if (req.ImageID != "" && !digestPattern.MatchString(req.ImageID)) || (req.Enabled && req.ImageID == "") {
		return errors.New("invalid MCP rollback image identity")
	}
	current, err := c.owned(ctx, cli, ContainerName)
	if err != nil {
		return err
	}
	previous, err := c.owned(ctx, cli, previousName)
	if err != nil {
		return err
	}
	var target *container.InspectResponse
	for _, candidate := range []*container.InspectResponse{current, previous} {
		if candidate != nil && candidate.Image == req.ImageID && candidate.Config.Labels[imageLabel] == req.Image && candidate.Config.Labels[portLabel] == strconv.Itoa(req.Port) {
			target = candidate
			break
		}
	}
	if target == nil {
		if !req.Enabled {
			if isRunning(current) {
				return stopContainer(ctx, cli, current.ID)
			}
			return nil
		}
		return errors.New("the previous MCP runtime instance is unavailable for rollback")
	}
	verified, err := c.verify(ctx, cli, target.Image)
	if err != nil {
		return err
	}
	if !matchesRuntimeWithCapabilities(ctx, cli, target, req.ImageID, req, verified.metadata) {
		return errors.New("the previous MCP runtime configuration is unsafe or incompatible")
	}
	if req.Enabled {
		if err = c.checkDirectory(); err != nil {
			return err
		}
	}
	if target == previous {
		if isRunning(previous) {
			return errors.New("MCP previous container is unexpectedly running")
		}
		return c.restorePrevious(ctx, cli, current, previous, req, verified.metadata)
	}
	if !req.Enabled {
		if isRunning(current) {
			return stopContainer(ctx, cli, current.ID)
		}
		return nil
	}
	if !isRunning(current) {
		if err = cli.ContainerStart(ctx, current.ID, container.StartOptions{}); err != nil {
			return errors.New("MCP rollback instance failed to start")
		}
	}
	return c.waitHealthy(ctx, cli, current.ID, req, verified.metadata)
}

// rollbackAbsent removes only the fixed owned instance created by a failed
// first installation. It never resolves a tag, pulls, or creates a runtime.
func (c *Controller) rollbackAbsent(ctx context.Context, cli DockerClient, req Request) error {
	if req.Enabled || !digestPattern.MatchString(req.ImageID) {
		return errors.New("invalid MCP absent-runtime rollback identity")
	}
	current, err := c.owned(ctx, cli, ContainerName)
	if err != nil || current == nil {
		return err
	}
	if current.Image != req.ImageID || current.Config.Labels[imageLabel] != req.Image || current.Config.Labels[portLabel] != strconv.Itoa(req.Port) {
		return errors.New("MCP runtime changed after installation; absent-runtime rollback was rejected")
	}
	if _, err = c.resolve(ctx, cli, current.Image); err != nil {
		return err
	}
	verified, err := c.verify(ctx, cli, current.Image)
	if err != nil {
		return err
	}
	if !matchesRuntimeWithCapabilities(ctx, cli, current, req.ImageID, req, verified.metadata) {
		return errors.New("MCP installed runtime configuration is unsafe or incompatible")
	}
	if err = cli.ContainerRemove(ctx, current.ID, container.RemoveOptions{Force: true}); err != nil && !errdefs.IsNotFound(err) {
		return errors.New("MCP failed installation could not be removed")
	}
	return nil
}

func (c *Controller) waitHealthy(ctx context.Context, cli DockerClient, id string, req Request, meta metadata) error {
	timeout := 15 * time.Second
	if req.Operation == "install" {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		if ctx.Err() != nil {
			return errors.New("MCP container did not become healthy before the timeout")
		}
		info, err := cli.ContainerInspect(ctx, id)
		if err == nil && isRunning(&info) {
			if info.Config == nil || info.Config.Labels[ownerLabel] != "true" || !matchesRuntimeWithCapabilities(ctx, cli, &info, req.ImageID, req, meta) {
				return errors.New("MCP container configuration or metadata does not match the verified image")
			}
			health, healthErr := c.health(ctx, req.Port)
			if healthErr == nil && ctx.Err() == nil && validMetadata(health) && health.Status == "ok" && health.AdapterVersion == meta.AdapterVersion {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return errors.New("MCP container did not become healthy before the timeout")
		case <-time.After(250 * time.Millisecond):
		}
	}
}
