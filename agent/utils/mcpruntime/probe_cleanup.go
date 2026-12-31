package mcpruntime

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
)

const (
	probePrefix = ContainerName + "-probe-"
	probeLabel  = "io.1panel.mcp.probe-id"
)

func probeContextError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errdefs.IsDeadlineExceeded(err) || os.IsTimeout(err) {
		return context.DeadlineExceeded
	}
	if errdefs.IsCanceled(err) {
		return context.Canceled
	}
	return nil
}

func (c *Controller) retryProbeCleanup(cli DockerClient, probeID, imageID, flag string) {
	host := cli.DaemonHost()
	select {
	case c.probeCleanups <- struct{}{}:
		go func() {
			defer func() { <-c.probeCleanups }()
			cleanupClient, err := c.newClient()
			if err != nil {
				return
			}
			defer cleanupClient.Close()
			if cleanupClient.DaemonHost() == host {
				cleanupProbe(cleanupClient, probeID, imageID, flag)
			}
		}()
	default:
		cleanupProbe(cli, probeID, imageID, flag)
	}
}

func cleanupProbe(cli DockerClient, probeID, imageID, flag string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	name := probePrefix + probeID
	for delay := 250 * time.Millisecond; ctx.Err() == nil; delay = min(2*delay, 4*time.Second) {
		info, err := cli.ContainerInspect(ctx, name)
		if err == nil {
			if info.ContainerJSONBase == nil || info.ID == "" || strings.TrimPrefix(info.Name, "/") != name ||
				info.Image != imageID || info.Config == nil || info.Config.Labels[ownerLabel] != "true" ||
				info.Config.Labels[probeLabel] != probeID || len(info.Config.Entrypoint) != 1 ||
				info.Config.Entrypoint[0] != adapterBinary || len(info.Config.Cmd) != 1 || info.Config.Cmd[0] != flag {
				return
			}
			err = cli.ContainerRemove(ctx, info.ID, container.RemoveOptions{Force: true})
			if err == nil || errdefs.IsNotFound(err) {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
