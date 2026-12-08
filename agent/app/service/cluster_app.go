package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/i18n"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/1Panel-dev/1Panel/agent/utils/re"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/errdefs"
)

type AppEditionHooks struct {
	ProbeClusterDatabase       func(context.Context, model.AppInstall, string) error
	InitializeMySQLReplication func(context.Context, model.AppInstall) error
}

var appEditionHooks AppEditionHooks

func RegisterAppEditionHooks(hooks AppEditionHooks) {
	appEditionHooks = hooks
}

func appInstanceTaskName(install model.AppInstall, operation string) string {
	if constant.IsClusterApp(install.App.Key) {
		return i18n.GetMsgWithMap("TaskClusterMemberOperation", map[string]interface{}{
			"operation": i18n.GetMsgByKey(operation), "name": install.Name,
		})
	}
	return task.GetTaskName(install.Name, operation, task.TaskScopeApp)
}

func newAppInstanceTask(install model.AppInstall, operation, taskID string) (*task.Task, error) {
	return task.NewTask(appInstanceTaskName(install, operation), operation, task.TaskScopeApp, taskID, install.ID)
}

func validateClusterAppInstall(key, version string, cluster bool) error {
	if !cluster {
		if constant.IsClusterApp(key) {
			return buserr.New("ErrClusterAppOnly")
		}
		return nil
	}
	base, master := strings.CutSuffix(version, "-master")
	if !master {
		base, _ = strings.CutSuffix(version, "-slave")
	}
	if !constant.IsClusterApp(key) || base == "" || base == version {
		return buserr.New("ErrInvalidParams")
	}
	return nil
}

func waitClusterInstallReady(t *task.Task, install model.AppInstall) error {
	probeDatabase := appEditionHooks.ProbeClusterDatabase
	if probeDatabase == nil {
		return buserr.New("ErrClusterAppOnly")
	}
	ctx, cancel := context.WithTimeout(t.TaskCtx, containerHealthCheckMaxWait+10*time.Second)
	defer cancel()

	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return buserr.WithErr("ErrClusterInstallDockerUnavailable", err)
	}
	defer cli.Close()

	info, err := inspectClusterStartupContainer(ctx, cli, install)
	if err != nil {
		return buserr.WithNameAndErr("ErrClusterInstallContainerInspect", install.Name, err)
	}
	if info.ContainerJSONBase == nil || info.ID == "" {
		return buserr.WithName("ErrContainerNotFound", install.Name)
	}
	name := strings.TrimPrefix(info.Name, "/")
	if name == "" {
		name = install.Name
	}
	probeInstall := install
	probeInstall.ContainerName = info.ID
	probe := func(ctx context.Context) error {
		return probeDatabase(ctx, probeInstall, cli.DaemonHost())
	}
	err = checkContainerRunningState(info)
	if err == nil {
		err = waitContainerReady(ctx, cli, info.ID, probe)
	}
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}

	var tty bool
	var env []string
	if info.Config != nil {
		tty, env = info.Config.Tty, info.Config.Env
	}
	redact := clusterInstallDiagnosticRedactor(install.Env, env)
	reason := strings.ReplaceAll(redact(err.Error()), "\n", " ")
	t.Logf("%s | %s", name, reason)
	logs, logErr := readContainerStartupLogs(ctx, cli, info.ID, tty, "10", 64<<10)
	if logErr != nil {
		t.Log(i18n.GetWithNameAndErr("ContainerDiagnosticLogsFailed", name, errors.New(redact(logErr.Error()))))
	}
	if logs = strings.TrimSpace(redact(logs)); logs != "" {
		const maxLogBytes = 4 << 10
		if len(logs) > maxLogBytes {
			logs = "…\n" + strings.ToValidUTF8(logs[len(logs)-maxLogBytes:], "")
		}
		for line := range strings.SplitSeq(logs, "\n") {
			t.Logf("%s | %s", name, line)
		}
	}
	global.LOG.Warnf("cluster container %s did not become ready: %s", name, reason)
	return buserr.WithName("ErrClusterInstallContainerStartup", name)
}

type clusterStartupContainerClient interface {
	containerInspectClient
	ContainerList(context.Context, container.ListOptions) ([]container.Summary, error)
}

func inspectClusterStartupContainer(ctx context.Context, cli clusterStartupContainerClient, install model.AppInstall) (container.InspectResponse, error) {
	if name := install.ContainerName; name != "" && !strings.Contains(name, ",") {
		info, err := cli.ContainerInspect(ctx, name)
		if install.ServiceName == "" || (err != nil && !errdefs.IsNotFound(err)) {
			return info, err
		}
		if err == nil && (info.Config == nil || info.Config.Labels[composeServiceLabel] == "" ||
			info.Config.Labels[composeServiceLabel] == install.ServiceName) {
			return info, nil
		}
	}
	if install.ServiceName == "" {
		return container.InspectResponse{}, buserr.WithName("ErrContainerNotFound", install.Name)
	}
	members, err := cli.ContainerList(ctx, container.ListOptions{
		All:     true,
		Filters: filters.NewArgs(filters.Arg("label", composeWorkdirLabel+"="+install.GetPath())),
	})
	if err != nil {
		return container.InspectResponse{}, err
	}
	id := clusterDatabaseContainerID(members, install.ServiceName)
	if id == "" {
		return container.InspectResponse{}, buserr.WithName("ErrContainerNotFound", install.ServiceName)
	}
	return cli.ContainerInspect(ctx, id)
}

func clusterDatabaseContainerID(members []container.Summary, serviceName string) string {
	id := ""
	for _, member := range members {
		if member.Labels[composeServiceLabel] != serviceName || strings.EqualFold(member.Labels["com.docker.compose.oneoff"], "true") {
			continue
		}
		if id != "" {
			return ""
		}
		id = member.ID
	}
	return id
}

func clusterInstallDiagnosticRedactor(installEnv string, containerEnv []string) func(string) string {
	var secrets []string
	collect := func(key, value string) {
		if value == "" {
			return
		}
		key = strings.ToUpper(key)
		for _, marker := range []string{"PASSWORD", "PASSWD", "_PWD", "SECRET", "TOKEN", "API_KEY", "PRIVATE_KEY", "_AUTH", "COOKIE"} {
			if strings.Contains(key, marker) {
				encoded, _ := json.Marshal(value)
				secrets = append(secrets, value, url.QueryEscape(value), url.PathEscape(value), string(encoded[1:len(encoded)-1]))
				return
			}
		}
	}
	var params map[string]any
	if json.Unmarshal([]byte(installEnv), &params) == nil {
		for key, value := range params {
			if value, ok := value.(string); ok {
				collect(key, value)
			}
		}
	}
	for _, entry := range containerEnv {
		key, value, _ := strings.Cut(entry, "=")
		collect(key, value)
	}
	slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	replacements := make([]string, 0, len(secrets)*2)
	for _, secret := range secrets {
		replacements = append(replacements, secret, "[REDACTED]")
	}
	replacer := strings.NewReplacer(replacements...)
	return func(message string) string {
		message = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) && r != '\n' && r != '\t' {
				return -1
			}
			return r
		}, message)
		message = replacer.Replace(message)
		message = re.AIErrorAuthRegex.ReplaceAllString(message, "$1 [REDACTED]")
		return re.AIErrorSecretRegex.ReplaceAllString(message, "$1[REDACTED]")
	}
}
