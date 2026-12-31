package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/i18n"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/dto/response"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/cmd/server/nginx_conf"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	cmd2 "github.com/1Panel-dev/1Panel/agent/utils/cmd"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"github.com/pkg/errors"
	"github.com/subosito/gotenv"
	"gopkg.in/yaml.v3"
)

func handleRuntime(create request.RuntimeCreate, runtime *model.Runtime, fileOp files.FileOp, appVersionDir string) (err error) {
	runtimeDir := path.Join(global.Dir.RuntimeDir, create.Type)
	projectDir := path.Join(runtimeDir, create.Name)
	if create.CodeDir != "" && isPathInsideOrEqual(projectDir, create.CodeDir) {
		return buserr.New("ErrRuntimeProjectDirContainsCodeDir")
	}
	if err = fileOp.CopyDir(appVersionDir, runtimeDir); err != nil {
		return
	}
	versionDir := path.Join(runtimeDir, filepath.Base(appVersionDir))
	cleanupTarget := versionDir
	defer func() {
		if err != nil {
			_ = fileOp.DeleteDir(cleanupTarget)
		}
	}()
	if err = fileOp.Rename(versionDir, projectDir); err != nil {
		return
	}
	cleanupTarget = projectDir
	composeContent, envContent, _, err := handleParams(create, projectDir)
	if err != nil {
		return
	}
	runtime.DockerCompose = string(composeContent)
	runtime.Env = string(envContent)
	runtime.Status = constant.StatusCreating
	runtime.CodeDir = create.CodeDir
	return
}

func runtimeNodeShouldInstallDependencies(create request.RuntimeCreate) bool {
	return create.NodeConfig.Install == nil || *create.NodeConfig.Install
}

func isPathInsideOrEqual(baseDir, targetDir string) bool {
	baseAbs := resolveRuntimePath(baseDir)
	targetAbs := resolveRuntimePath(targetDir)
	rel, err := filepath.Rel(baseAbs, targetAbs)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

func resolveRuntimePath(dir string) string {
	cleanDir := filepath.Clean(dir)
	if realDir, err := filepath.EvalSymlinks(cleanDir); err == nil {
		return realDir
	}
	if absDir, err := filepath.Abs(cleanDir); err == nil {
		return absDir
	}
	return cleanDir
}

func handlePHP(create request.RuntimeCreate, runtime *model.Runtime, fileOp files.FileOp, appVersionDir string) (err error) {
	runtimeDir := path.Join(global.Dir.RuntimeDir, create.Type)
	projectDir := path.Join(runtimeDir, create.Name)
	if create.CodeDir != "" && isPathInsideOrEqual(projectDir, create.CodeDir) {
		return buserr.New("ErrRuntimeProjectDirContainsCodeDir")
	}
	if err = fileOp.CopyDirWithNewName(appVersionDir, runtimeDir, create.Name); err != nil {
		return
	}
	defer func() {
		if err != nil {
			_ = fileOp.DeleteDir(projectDir)
		}
	}()

	version, ok := create.Params["PHP_VERSION"]
	if ok {
		extensionsDir := path.Join(projectDir, "extensions", getExtensionDir(version.(string)))
		_ = fileOp.CreateDir(extensionsDir, 0755)
	}

	composeContent, envContent, forms, err := handleParams(create, projectDir)
	if err != nil {
		return
	}
	runtime.DockerCompose = string(composeContent)
	runtime.Env = string(envContent)
	runtime.Params = string(forms)
	runtime.Status = constant.StatusBuilding
	return
}

func startRuntime(runtime *model.Runtime) {
	_ = startRuntimeWithResult(runtime)
}

func startRuntimeWithResult(runtime *model.Runtime) error {
	if err := runComposeCmdWithLog("up", runtime.GetComposePath(), runtime.GetLogPath()); err != nil {
		runtime.Status = constant.StatusError
		runtime.Message = err.Error()
		_ = runtimeRepo.Save(runtime)
		return err
	}

	if err := SyncRuntimeContainerStatus(runtime); err != nil {
		runtime.Status = constant.StatusError
		runtime.Message = err.Error()
		_ = runtimeRepo.Save(runtime)
		return err
	}
	return nil
}

func recreateRuntimeWithResult(runtime *model.Runtime) error {
	err := runComposeCmdWithLog("up", runtime.GetComposePath(), runtime.GetLogPath(), "--force-recreate")
	if err == nil {
		err = SyncRuntimeContainerStatus(runtime)
	}
	if err != nil {
		runtime.Status = constant.StatusError
		runtime.Message = err.Error()
		if saveErr := runtimeRepo.Save(runtime); saveErr != nil {
			return fmt.Errorf("%w; save runtime status: %w", err, saveErr)
		}
		return err
	}
	if runtime.Status != constant.StatusRunning {
		return fmt.Errorf("runtime %s did not reach running status: %s: %s", runtime.Name, runtime.Status, runtime.Message)
	}
	return nil
}

func reCreateRuntime(runtime *model.Runtime) {
	var err error
	defer func() {
		if err != nil {
			runtime.Status = constant.StatusError
			runtime.Message = err.Error()
			_ = runtimeRepo.Save(runtime)
		}
	}()
	if err = runComposeCmdWithLog("down", runtime.GetComposePath(), runtime.GetLogPath()); err != nil {
		return
	}
	if err = runComposeCmdWithLog("up", runtime.GetComposePath(), runtime.GetLogPath()); err != nil {
		return
	}
	if err := SyncRuntimeContainerStatus(runtime); err != nil {
		return
	}
}

func getComposeCmd(composePath, operate string, projectName ...string) *exec.Cmd {
	return getComposeCmdWithEnv(composePath, operate, "", projectName...)
}

func getComposeCmdWithEnv(composePath, operate, envFile string, projectName ...string) *exec.Cmd {
	dockerCommand := global.CONF.DockerConfig.Command
	args := make([]string, 0, 9)
	if envFile != "" {
		args = append(args, "--env-file", envFile)
	}
	if len(projectName) > 0 && strings.TrimSpace(projectName[0]) != "" {
		args = append(args, "--project-name", projectName[0])
	}
	args = append(args, "-f", composePath, operate)
	if operate == "up" {
		args = append(args, "-d")
	}
	var cmd *exec.Cmd
	if dockerCommand == "docker-compose" {
		cmd = exec.Command("docker-compose", args...)
	} else {
		cmd = exec.Command("docker", append([]string{"compose"}, args...)...)
	}
	return cmd
}

func runComposeCmdWithLog(operate string, composePath string, logPath string, extraArgs ...string) error {
	cmd := getComposeCmd(composePath, operate)
	cmd.Args = append(cmd.Args, extraArgs...)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, constant.FilePerm)
	if err != nil {
		global.LOG.Errorf("Failed to open log file: %v", err)
		return err
	}
	defer logFile.Close()
	multiWriterStdout := io.MultiWriter(os.Stdout, logFile)
	cmd.Stdout = multiWriterStdout
	var stderrBuf bytes.Buffer
	multiWriterStderr := io.MultiWriter(&stderrBuf, logFile, os.Stderr)
	cmd.Stderr = multiWriterStderr

	err = cmd.Run()
	if err != nil {
		return errors.New(buserr.New("ErrRuntimeStart").Error() + ":" + stderrBuf.String())
	}
	return nil
}

func updateRuntimeContainerError(cli docker.Client, containerID string, runtime *model.Runtime) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	message, err := cli.ContainerStateError(ctx, containerID)
	if err != nil {
		global.LOG.Warnf("Failed to inspect runtime container %s: %v", containerID, err)
		return
	}
	// Clear the old summary when the engine has no error; the UI provides guidance.
	runtime.Message = message
}

func SyncRuntimesStatus(runtimes []model.Runtime) error {
	cli, err := docker.NewClient()
	if err != nil {
		return err
	}
	defer cli.Close()
	var containerNames []string
	runtimeContainer := make(map[string]int)
	for index, runtime := range runtimes {
		containerNames = append(containerNames, runtime.ContainerName)
		runtimeContainer["/"+runtime.ContainerName] = index
	}
	containers, err := cli.ListContainersByName(containerNames)
	if err != nil {
		return err
	}
	for _, contain := range containers {
		if index, ok := runtimeContainer[contain.Names[0]]; ok {
			if runtimes[index].Status == constant.StatusBuilding || runtimes[index].Status == constant.StatusCreating || runtimes[index].Status == constant.StatusReCreating {
				delete(runtimeContainer, contain.Names[0])
				continue
			}
			switch contain.State {
			case "exited":
				runtimes[index].Status = constant.StatusError
				updateRuntimeContainerError(cli, contain.ID, &runtimes[index])
			case "running":
				updateRunningStatus(&runtimes[index])
			case "paused":
				runtimes[index].Status = constant.StatusStopped
			case "restarting":
				runtimes[index].Status = constant.StatusRestarting
			}
			_ = runtimeRepo.SaveStatus(&runtimes[index])
			delete(runtimeContainer, contain.Names[0])
		}
	}
	for _, index := range runtimeContainer {
		if runtimes[index].Status != constant.StatusBuilding && runtimes[index].Status != constant.StatusCreating && runtimes[index].Status != constant.StatusReCreating {
			runtimes[index].Status = constant.StatusStopped
		}
	}
	return nil
}

func SyncRuntimeContainerStatus(runtime *model.Runtime) error {
	env, err := gotenv.Unmarshal(runtime.Env)
	if err != nil {
		return err
	}
	var containerNames []string
	if containerName, ok := env["CONTAINER_NAME"]; !ok {
		return buserr.New("ErrContainerNameNotFound")
	} else {
		containerNames = append(containerNames, containerName)
	}
	cli, err := docker.NewClient()
	if err != nil {
		return err
	}
	defer cli.Close()
	containers, err := cli.ListContainersByName(containerNames)
	if err != nil {
		return err
	}
	if len(containers) == 0 {
		return buserr.WithNameAndErr("ErrContainerNotFound", containerNames[0], nil)
	}
	container := containers[0]

	switch container.State {
	case "exited":
		runtime.Status = constant.StatusError
		updateRuntimeContainerError(cli, container.ID, runtime)
	case "running":
		updateRunningStatus(runtime)
	case "paused":
		runtime.Status = constant.StatusStopped
	default:
		if runtime.Status != constant.StatusBuilding {
			runtime.Status = constant.StatusStopped
		}
	}

	return runtimeRepo.SaveStatus(runtime)
}

func getRuntimeEnv(envStr, key string) string {
	env, err := gotenv.Unmarshal(envStr)
	if err != nil {
		return ""
	}
	if v, ok := env[key]; ok {
		return v
	}
	return ""
}

func deleteImageByID(oldImageID, imageName string, client docker.Client) {
	newImageID, err := client.GetImageIDByName(imageName)
	if err == nil && newImageID != oldImageID {
		global.LOG.Infof("delete imageID [%s] ", oldImageID)
		if err := client.DeleteImage(oldImageID); err != nil {
			global.LOG.Errorf("delete imageID [%s] error %v", oldImageID, err)
		} else {
			global.LOG.Infof("delete old image success")
		}
	}
}

func buildRuntime(runtime *model.Runtime, oldImageID string, oldEnv string, rebuild bool) {
	_ = buildRuntimeWithResult(runtime, oldImageID, oldEnv, rebuild, nil)
}

func buildRuntimeWithResult(runtime *model.Runtime, oldImageID string, oldEnv string, rebuild bool, taskItem *task.Task) (resultErr error) {
	runtimePath := runtime.GetPath()
	composePath := runtime.GetComposePath()
	logPath := runtime.GetLogPath()

	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|os.O_APPEND, constant.FilePerm)
	if err != nil {
		global.LOG.Errorf("failed to open log file: %v", err)
		runtime.Status = constant.StatusError
		runtime.Message = err.Error()
		_ = runtimeRepo.Save(runtime)
		return err
	}
	defer func() {
		_ = logFile.Close()
	}()
	defer func() {
		if resultErr != nil {
			runtime.Message = resultErr.Error()
			if runtime.Status != constant.StatusStartErr {
				runtime.Status = constant.StatusError
			}
		}
		if saveErr := runtimeRepo.Save(runtime); resultErr == nil {
			resultErr = saveErr
		}
	}()

	newPHPVersion := getRuntimeEnv(runtime.Env, "PHP_VERSION")
	oldPHPVersion := getRuntimeEnv(oldEnv, "PHP_VERSION")
	if newPHPVersion != oldPHPVersion {
		_ = os.Rename(path.Join(runtimePath, "extensions", getExtensionDir(oldPHPVersion)), path.Join(runtimePath, "extensions", getExtensionDir(newPHPVersion)))
	}

	progress := phpBuildProgress{task: taskItem, detail: logFile}
	if err = progress.run("PHPBuildImage", time.Hour, getComposeCmd(composePath, "build").Args...); err != nil {
		return err
	}
	down := getComposeCmd(composePath, constant.RuntimeDown).Args
	up := getComposeCmd(composePath, constant.RuntimeUp).Args
	if err = progress.run("PHPBuildStartContainer", 20*time.Minute, down...); err != nil {
		return err
	}
	client, err := docker.NewClient()
	if err != nil {
		fmt.Fprintln(logFile, err)
		return fmt.Errorf("%s: %s", i18n.Get("PHPBuildStartContainer"), i18n.Get("PHPBuildSeeLog"))
	}
	defer client.Close()
	runtime.Message = ""
	if rebuild && runtime.ID > 0 {
		extensionsStr := getRuntimeEnv(runtime.Env, "PHP_EXTENSIONS")
		extensionsArray := strings.Split(extensionsStr, ",")
		oldExtensionStr := getRuntimeEnv(oldEnv, "PHP_EXTENSIONS")
		oldExtensionArray := strings.Split(oldExtensionStr, ",")
		var delExtensions []string
		for _, oldExt := range oldExtensionArray {
			exist := false
			for _, ext := range extensionsArray {
				if oldExt == ext {
					exist = true
					break
				}
			}
			if !exist {
				delExtensions = append(delExtensions, oldExt)
			}
		}
		if err = unInstallPHPExtension(runtime, delExtensions); err != nil {
			_, _ = logFile.WriteString(fmt.Sprintf("unInstallPHPExtension error %v", err))
		}
	}

	if err = progress.run("PHPBuildStartContainer", 20*time.Minute, up...); err != nil {
		runtime.Status = constant.StatusStartErr
		return err
	}
	deleteImageID := ""
	var failedExtensions []string
	extensions := getRuntimeEnv(runtime.Env, "PHP_EXTENSIONS")
	if extensions != "" {
		deleteImageID, _ = client.GetImageIDByName(runtime.Image)
		output, err := progress.runWithStdout("PHPBuildInstallExtensions", time.Hour, "docker", "exec", "-i", runtime.ContainerName, "install-ext", extensions, "--allow-partial")
		if err != nil {
			return err
		}
		failedExtensions, err = readPHPExtensionFailures(output, extensions)
		if err != nil {
			fmt.Fprintln(logFile, err)
			return fmt.Errorf("%s: %w", i18n.Get("PHPBuildInstallExtensions"), err)
		}
		if len(failedExtensions) > 0 {
			logPHPExtensionFailures(logFile, taskItem, runtime.ContainerName, failedExtensions)
			if err := progress.run("PHPBuildInstallExtensions", 30*time.Second, "docker", "exec", runtime.ContainerName, "php-fpm", "-t"); err != nil {
				runtime.Status = constant.StatusStartErr
				return err
			}
		}
		if err = progress.run("PHPBuildCommitImage", 10*time.Minute, "docker", "commit", runtime.ContainerName, runtime.Image); err != nil {
			return err
		}
	}
	handlePHPDir(*runtime)
	for _, args := range [][]string{down, up} {
		if err = progress.run("PHPBuildApplyConfig", 20*time.Minute, args...); err != nil {
			runtime.Status = constant.StatusStartErr
			return err
		}
	}
	if len(failedExtensions) > 0 {
		var taskCtx context.Context
		if taskItem != nil {
			taskCtx = taskItem.TaskCtx
		}
		if err := waitForPHPFPM(taskCtx, runtime.ContainerName); err != nil {
			return markPHPStartFailed(runtime, logFile, err)
		}
	}
	if oldImageID != "" {
		deleteImageByID(oldImageID, runtime.Image, client)
	}
	if deleteImageID != "" {
		deleteImageByID(deleteImageID, runtime.Image, client)
	}
	runtime.Status = constant.StatusRunning
	return nil
}

func readPHPExtensionFailures(output, requested string) ([]string, error) {
	const failurePrefix = "1PANEL_PHP_EXTENSION_FAILURES="
	lastLine := strings.TrimSpace(output)
	if index := strings.LastIndexByte(lastLine, '\n'); index != -1 {
		lastLine = lastLine[index+1:]
	}
	payload, found := strings.CutPrefix(lastLine, failurePrefix)
	if !found {
		return nil, nil
	}
	var failures []string
	if err := json.Unmarshal([]byte(payload), &failures); err != nil {
		return nil, fmt.Errorf("invalid PHP extension installation result: %w", err)
	}
	allowed := make(map[string]struct{})
	for _, extension := range strings.Split(requested, ",") {
		allowed[strings.TrimSpace(extension)] = struct{}{}
	}
	for _, extension := range failures {
		if _, ok := allowed[extension]; !ok || extension == "" {
			return nil, fmt.Errorf("unexpected PHP extension in installation result: %q", extension)
		}
	}
	return failures, nil
}

func logPHPExtensionFailures(logWriter io.Writer, taskItem *task.Task, container string, extensions []string) {
	message := i18n.GetWithName("PHPExtensionsInstallWarning", strings.Join(extensions, ", "))
	message += "\n" + i18n.GetMsgByKey("PHPExtensionsInstallManually")
	quote := func(value string) string {
		return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
	}
	for _, extension := range extensions {
		message += "\ndocker exec -it " + quote(container) + " install-ext " + quote(extension)
	}
	_, _ = fmt.Fprintln(logWriter, message)
	if taskItem != nil {
		taskItem.Log(message)
	}
}

func checkPHPFPM(ctx context.Context, container string) error {
	cmdMgr := cmd2.NewCommandMgr(cmd2.WithContext(ctx), cmd2.WithTimeout(2*time.Second))
	output, err := cmdMgr.RunWithStdout("docker", "top", container, "-eo", "pid,stat,comm")
	if err != nil {
		return err
	}
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[2] == "php-fpm" && !strings.HasPrefix(fields[1], "Z") {
			return nil
		}
	}
	return errors.New("PHP-FPM process not found")
}

func updateRunningStatus(runtime *model.Runtime) {
	// Supervisor can remain running even if PHP-FPM failed to start.
	if runtime.Type == constant.RuntimePHP && runtime.Status == constant.StatusStartErr {
		if err := checkPHPFPM(context.Background(), runtime.ContainerName); err != nil {
			return
		}
		runtime.Message = ""
	}
	runtime.Status = constant.StatusRunning
}

func waitForPHPFPM(parent context.Context, container string) error {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		err := checkPHPFPM(ctx, container)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s: %w", i18n.GetMsgByKey("ErrRuntimeStart"), err)
		case <-ticker.C:
		}
	}
}

func markPHPStartFailed(runtime *model.Runtime, logWriter io.Writer, err error) error {
	runtime.Status = constant.StatusStartErr
	runtime.Message = err.Error()
	_, _ = fmt.Fprintln(logWriter, err)
	return err
}

func handleParams(create request.RuntimeCreate, projectDir string) (composeContent []byte, envContent []byte, forms []byte, err error) {
	fileOp := files.NewFileOp()
	composeContent, err = fileOp.GetContent(path.Join(projectDir, "docker-compose.yml"))
	if err != nil {
		return
	}
	envPath := path.Join(projectDir, ".env")
	if !fileOp.Stat(envPath) {
		_ = fileOp.CreateFile(envPath)
	}
	env, err := gotenv.Read(envPath)
	if err != nil {
		return
	}
	for k := range env {
		if isComposePortEnvKey(k) || strings.Contains(k, "APP_PORT") {
			delete(env, k)
		}
	}
	switch create.Type {
	case constant.RuntimePHP:
		create.Params["IMAGE_NAME"] = create.Image
		var fromYml []byte
		fromYml, err = fileOp.GetContent(path.Join(projectDir, "data.yml"))
		if err != nil {
			return
		}
		var data dto.PHPForm
		err = yaml.Unmarshal(fromYml, &data)
		if err != nil {
			return
		}
		formFields := data.AdditionalProperties.FormFields
		forms, err = json.MarshalIndent(map[string]interface{}{
			"formFields": formFields,
		}, "", "  ")
		if err != nil {
			return
		}
		if extends, ok := create.Params["PHP_EXTENSIONS"]; ok {
			if extendsArray, ok := extends.([]interface{}); ok {
				strArray := make([]string, len(extendsArray))
				for i, v := range extendsArray {
					strArray[i] = strings.ToLower(fmt.Sprintf("%v", v))
				}
				create.Params["PHP_EXTENSIONS"] = strings.Join(strArray, ",")
			}
		}
		create.Params["CONTAINER_PACKAGE_URL"] = create.Source
		siteDir, _ := settingRepo.Get(settingRepo.WithByKey("WEBSITE_DIR"))
		if siteDir.Value == "" {
			siteDir.Value = path.Join(global.Dir.BaseDir, "1panel", "www")
		}
		create.Params["PANEL_WEBSITE_DIR"] = siteDir.Value
		composeContent, err = handleEnvironments(env, composeContent, create, projectDir)
		if err != nil {
			return
		}
	case constant.RuntimeNode:
		create.Params["CODE_DIR"] = create.CodeDir
		create.Params["NODE_VERSION"] = create.Version
		if runtimeNodeShouldInstallDependencies(create) {
			create.Params["RUN_INSTALL"] = "1"
		} else {
			create.Params["RUN_INSTALL"] = "0"
		}
		create.Params["CONTAINER_PACKAGE_URL"] = create.Source
		composeContent, err = handleCompose(env, composeContent, create, projectDir)
		if err != nil {
			return
		}
	case constant.RuntimeJava:
		create.Params["CODE_DIR"] = create.CodeDir
		create.Params["JAVA_VERSION"] = create.Version
		composeContent, err = handleCompose(env, composeContent, create, projectDir)
		if err != nil {
			return
		}
	case constant.RuntimeGo:
		create.Params["CODE_DIR"] = create.CodeDir
		create.Params["GO_VERSION"] = create.Version
		composeContent, err = handleCompose(env, composeContent, create, projectDir)
		if err != nil {
			return
		}
	case constant.RuntimePython:
		create.Params["CODE_DIR"] = create.CodeDir
		create.Params["PYTHON_VERSION"] = create.Version
		composeContent, err = handleCompose(env, composeContent, create, projectDir)
		if err != nil {
			return
		}
	case constant.RuntimeDotNet:
		create.Params["CODE_DIR"] = create.CodeDir
		create.Params["DOTNET_VERSION"] = create.Version
		composeContent, err = handleCompose(env, composeContent, create, projectDir)
		if err != nil {
			return
		}
	}

	newMap := make(map[string]string)
	MergeAppEnvironment(create.Params, newMap)
	delete(newMap, constant.CPUS)
	delete(newMap, constant.MemoryLimit)
	maps.Copy(env, newMap)

	envStr, err := gotenv.Marshal(env)
	if err != nil {
		return
	}
	if err = gotenv.Write(env, envPath); err != nil {
		return
	}
	envContent = []byte(envStr)
	return
}

func handleEnvironments(env gotenv.Env, composeContent []byte, create request.RuntimeCreate, projectDir string) (composeByte []byte, err error) {
	composeMap := make(map[string]interface{})
	if err = yaml.Unmarshal(composeContent, &composeMap); err != nil {
		return
	}
	services, serviceValid := composeMap["services"].(map[string]interface{})
	if !serviceValid {
		err = buserr.New("ErrFileParse")
		return
	}
	serviceValue, err := runtimeComposeService(services, env, create)
	if err != nil {
		return nil, err
	}
	var environments []interface{}
	for _, e := range create.Environments {
		environments = append(environments, fmt.Sprintf("%s=%s", e.Key, e.Value))
	}
	delete(serviceValue, "environment")
	if len(environments) > 0 {
		serviceValue["environment"] = environments
	}
	composeByte, err = yaml.Marshal(composeMap)
	if err != nil {
		return
	}
	fileOp := files.NewFileOp()
	err = fileOp.SaveFile(path.Join(projectDir, "docker-compose.yml"), string(composeByte), constant.DirPerm)
	return
}

func handleCompose(env gotenv.Env, composeContent []byte, create request.RuntimeCreate, projectDir string) (composeByte []byte, err error) {
	existMap := make(map[string]interface{})
	composeMap := make(map[string]interface{})
	if err = yaml.Unmarshal(composeContent, &composeMap); err != nil {
		return
	}
	services, serviceValid := composeMap["services"].(map[string]interface{})
	if !serviceValid {
		err = buserr.New("ErrFileParse")
		return
	}
	serviceValue, err := runtimeComposeService(services, env, create)
	if err != nil {
		return nil, err
	}
	delete(serviceValue, "ports")
	if len(create.ExposedPorts) > 0 {
		var ports []interface{}
		for i, port := range create.ExposedPorts {
			containerPortStr, hostPortStr, hostIPStr, protocolStr := composePortEnvKeys(i)
			existMap[containerPortStr] = struct{}{}
			existMap[hostPortStr] = struct{}{}
			existMap[hostIPStr] = struct{}{}
			existMap[protocolStr] = struct{}{}
			ports = append(ports, formatComposePortMapping(hostIPStr, hostPortStr, containerPortStr, port.Protocol))
			create.Params[containerPortStr] = port.ContainerPort
			create.Params[hostPortStr] = port.HostPort
			create.Params[hostIPStr] = port.HostIP
			create.Params[protocolStr] = normalizeComposeProtocol(port.Protocol)
		}
		if create.Type == constant.RuntimePHP {
			ports = append(ports, "127.0.0.1:${PANEL_APP_PORT_HTTP}:9000")
		}
		serviceValue["ports"] = ports
	} else {
		if create.Type == constant.RuntimePHP {
			serviceValue["ports"] = []interface{}{"127.0.0.1:${PANEL_APP_PORT_HTTP}:9000"}
		}
	}
	var environments []interface{}
	for _, e := range create.Environments {
		environments = append(environments, fmt.Sprintf("%s=%s", e.Key, e.Value))
	}
	delete(serviceValue, "environment")
	if len(environments) > 0 {
		serviceValue["environment"] = environments
	}
	var volumes []interface{}
	defaultVolumes := make(map[string]string)
	switch create.Type {
	case constant.RuntimeNode, constant.RuntimeJava, constant.RuntimePython, constant.RuntimeDotNet:
		defaultVolumes = constant.RuntimeDefaultVolumes
	case constant.RuntimeGo:
		defaultVolumes = constant.GoDefaultVolumes
	case constant.RuntimePHP:
		defaultVolumes = constant.PHPDefaultVolumes
	}
	for k, v := range defaultVolumes {
		volumes = append(volumes, fmt.Sprintf("%s:%s", k, v))
	}
	for _, volume := range create.Volumes {
		volumes = append(volumes, formatComposeVolume(volume.Source, volume.Target, volume.Mode))
	}

	var extraHosts []interface{}
	for _, host := range create.ExtraHosts {
		extraHosts = append(extraHosts, fmt.Sprintf("%s:%s", host.Hostname, host.IP))
	}
	delete(serviceValue, "extra_hosts")
	if len(extraHosts) > 0 {
		serviceValue["extra_hosts"] = extraHosts
	}

	serviceValue["volumes"] = volumes
	for k := range env {
		if isComposePortEnvKey(k) {
			if _, ok := existMap[k]; !ok {
				delete(env, k)
			}
		}
	}

	composeByte, err = yaml.Marshal(composeMap)
	if err != nil {
		return
	}
	fileOp := files.NewFileOp()
	err = fileOp.SaveFile(path.Join(projectDir, "docker-compose.yml"), string(composeByte), constant.DirPerm)
	return
}

func checkContainerName(name string) error {
	dockerCli, err := docker.NewClient()
	if err != nil {
		return err
	}
	defer dockerCli.Close()
	names, err := dockerCli.ListContainersByName([]string{name})
	if err != nil {
		return err
	}
	if len(names) > 0 {
		return buserr.New("ErrContainerName")
	}
	return nil
}

func checkContainerStatus(name string) (string, error) {
	dockerCli, err := docker.NewClient()
	if err != nil {
		return "", err
	}
	defer dockerCli.Close()
	names, err := dockerCli.ListContainersByName([]string{name})
	if err != nil {
		return "", err
	}
	if len(names) > 0 {
		return names[0].State, nil
	}
	return "", nil
}

func delPHPExtensions(dir, phpExtensionDir, fileName, extName string) {
	fileOp := files.NewFileOp()
	_ = fileOp.DeleteFile(path.Join(phpExtensionDir, fileName))
	_ = fileOp.DeleteFile(path.Join(dir, "conf", "conf.d", "docker-php-ext-"+extName+".ini"))
	_ = removePHPIniExt(path.Join(dir, "conf", "php.ini"), fileName)
}

func unInstallPHPExtension(runtime *model.Runtime, delExtensions []string) error {
	dir := runtime.GetPath()
	var phpExtensions []response.SupportExtension
	if err := json.Unmarshal(nginx_conf.GetWebsiteFile("php_extensions.json"), &phpExtensions); err != nil {
		return err
	}
	phpVersion := getRuntimeEnv(runtime.Env, "PHP_VERSION")
	phpExtensionDir := path.Join(dir, "extensions", getExtensionDir(phpVersion))

	delMap := make(map[string]struct{})
	for _, del := range delExtensions {
		exist := false
		for _, ext := range phpExtensions {
			if ext.Name == del {
				exist = true
				delMap[ext.Check] = struct{}{}
				delPHPExtensions(dir, phpExtensionDir, ext.File, ext.Name)
				break
			}
		}
		if !exist {
			delMap[del] = struct{}{}
			delPHPExtensions(dir, phpExtensionDir, del+".so", del)
		}
	}
	extensions := getRuntimeEnv(runtime.Env, "PHP_EXTENSIONS")
	var (
		oldExts []string
		newExts []string
	)
	oldExts = strings.Split(extensions, ",")
	for _, ext := range oldExts {
		if _, ok := delMap[ext]; !ok {
			newExts = append(newExts, ext)
		}
	}
	newExtensions := strings.Join(newExts, ",")
	envs, err := gotenv.Unmarshal(runtime.Env)
	if err != nil {
		return err
	}
	envs["PHP_EXTENSIONS"] = newExtensions
	if err = gotenv.Write(envs, runtime.GetEnvPath()); err != nil {
		return err
	}
	envContent, err := gotenv.Marshal(envs)
	if err != nil {
		return err
	}
	runtime.Env = envContent
	return nil
}

func removePHPIniExt(filePath, extensionName string) error {
	file, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer file.Close()
	targetLine1 := `extension="` + extensionName + `"`
	targetLine2 := `zend_extension="` + extensionName + `"`

	tempFile, err := os.CreateTemp(path.Dir(filePath), "temp_*.txt")
	if err != nil {
		return err
	}
	defer tempFile.Close()

	scanner := bufio.NewScanner(file)
	writer := bufio.NewWriter(tempFile)

	for scanner.Scan() {
		line := scanner.Text()
		if !strings.Contains(line, targetLine1) && !strings.Contains(line, targetLine2) {
			_, err := writer.WriteString(line + "\n")
			if err != nil {
				return err
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return err
	}

	return os.Rename(tempFile.Name(), filePath)
}

func restartRuntime(runtime *model.Runtime) (err error) {
	if err = runComposeCmdWithLog(constant.RuntimeDown, runtime.GetComposePath(), runtime.GetLogPath()); err != nil {
		return
	}
	if err = runComposeCmdWithLog(constant.RuntimeUp, runtime.GetComposePath(), runtime.GetLogPath()); err != nil {
		return
	}
	return
}

func getDockerComposeEnvironments(yml []byte, containerName string) ([]request.Environment, error) {
	serviceNode, err := locateRuntimeComposeServiceNode(yml, containerName)
	if err != nil || serviceNode == nil {
		return nil, err
	}
	var service struct {
		Environment yaml.Node `yaml:"environment"`
	}
	if err := serviceNode.Decode(&service); err != nil {
		return nil, err
	}
	environment := &service.Environment
	if environment.Kind == yaml.AliasNode {
		environment = environment.Alias
	}
	var res []request.Environment
	switch environment.Kind {
	case yaml.MappingNode:
		for j := 0; j < len(environment.Content); j += 2 {
			res = append(res, request.Environment{Key: environment.Content[j].Value, Value: environment.Content[j+1].Value})
		}
	case yaml.SequenceNode:
		for _, item := range environment.Content {
			var entry string
			if err := item.Decode(&entry); err != nil {
				return nil, err
			}
			key, value, _ := strings.Cut(entry, "=")
			res = append(res, request.Environment{Key: key, Value: value})
		}
	case 0:
	default:
		return nil, fmt.Errorf("unsupported environment format")
	}
	return res, nil
}

func getDockerComposeVolumes(yml []byte, containerName string) ([]request.Volume, error) {
	serviceNode, err := locateRuntimeComposeServiceNode(yml, containerName)
	if err != nil || serviceNode == nil {
		return nil, err
	}
	var service struct {
		Volumes []string `yaml:"volumes"`
	}
	if err := serviceNode.Decode(&service); err != nil {
		return nil, err
	}
	var res []request.Volume
	for _, volume := range service.Volumes {
		envArray := strings.Split(volume, ":")
		source := envArray[0]
		target := ""
		if len(envArray) > 1 {
			target = envArray[1]
		}
		mode := ""
		if len(envArray) > 2 {
			mode = envArray[2]
		}
		res = append(res, request.Volume{
			Source: source,
			Target: target,
			Mode:   normalizeComposeVolumeMode(mode),
		})
	}
	return res, nil
}

func getDockerComposeExtraHosts(yml []byte, containerName string) ([]request.ExtraHost, error) {
	serviceNode, err := locateRuntimeComposeServiceNode(yml, containerName)
	if err != nil || serviceNode == nil {
		return nil, err
	}
	var service struct {
		ExtraHosts []string `yaml:"extra_hosts"`
	}
	if err := serviceNode.Decode(&service); err != nil {
		return nil, err
	}
	var res []request.ExtraHost
	for _, extraHosts := range service.ExtraHosts {
		envArray := strings.Split(extraHosts, ":")
		source := envArray[0]
		target := ""
		if len(envArray) > 1 {
			target = envArray[1]
		}
		res = append(res, request.ExtraHost{
			Hostname: source,
			IP:       target,
		})
	}
	return res, nil
}

func composePortCheckKey(port int, protocol string) string {
	return fmt.Sprintf("%d/%s", port, normalizeComposeProtocol(protocol))
}

func runtimeOwnedPortKeys(envStr string) map[string]struct{} {
	portKeys := make(map[string]struct{})
	envs, err := gotenv.Unmarshal(envStr)
	if err != nil {
		return portKeys
	}
	exposedPorts, err := loadComposeExposedPortsFromEnv(envs, "", false)
	if err != nil {
		return portKeys
	}
	for _, port := range exposedPorts {
		portKeys[composePortCheckKey(port.HostPort, port.Protocol)] = struct{}{}
	}
	return portKeys
}

func checkRuntimePortExist(port int, scanPort bool, runtimeID uint) error {
	return checkRuntimePortExistWithProtocol(port, "", scanPort, runtimeID)
}

func checkRuntimePortExistWithProtocol(port int, protocol string, scanPort bool, runtimeID uint) error {
	errMap := make(map[string]interface{})
	errMap["port"] = port
	appInstall, _ := appInstallRepo.GetFirst(appInstallRepo.WithPort(port))
	if appInstall.ID > 0 {
		errMap["type"] = i18n.GetMsgByKey("TYPE_APP")
		errMap["name"] = appInstall.Name
		return buserr.WithMap("ErrPortExist", errMap, nil)
	}
	opts := []repo.DBOption{runtimeRepo.WithPort(port)}
	if runtimeID > 0 {
		opts = append(opts, repo.WithByNOTID(runtimeID))
	}
	runtime, _ := runtimeRepo.GetFirst(context.Background(), opts...)
	if runtime != nil {
		errMap["type"] = i18n.GetMsgByKey("TYPE_RUNTIME")
		errMap["name"] = runtime.Name
		return buserr.WithMap("ErrPortExist", errMap, nil)
	}
	domain, _ := websiteDomainRepo.GetFirst(websiteDomainRepo.WithPort(port))
	if domain.ID > 0 {
		errMap["type"] = i18n.GetMsgByKey("TYPE_DOMAIN")
		errMap["name"] = domain.Domain
		return buserr.WithMap("ErrPortExist", errMap, nil)
	}
	if scanPort && isPortInUse(port, protocol) {
		return buserr.WithDetail("ErrPortInUsed", port, nil)
	}
	return nil
}

func getExtensionDir(version string) string {
	if strings.HasPrefix(version, "8.4") {
		return "no-debug-non-zts-20240924"
	}
	if strings.HasPrefix(version, "8.3") {
		return "no-debug-non-zts-20230831"
	}
	if strings.HasPrefix(version, "8.2") {
		return "no-debug-non-zts-20220829"
	}
	if strings.HasPrefix(version, "8.1") {
		return "no-debug-non-zts-20210902"
	}
	if strings.HasPrefix(version, "8.0") {
		return "no-debug-non-zts-20200930"
	}
	if strings.HasPrefix(version, "7.4") {
		return "no-debug-non-zts-20190902"
	}
	if strings.HasPrefix(version, "7.3") {
		return "no-debug-non-zts-20180731"
	}
	if strings.HasPrefix(version, "7.2") {
		return "no-debug-non-zts-20170718"
	}
	if strings.HasPrefix(version, "7.1") {
		return "no-debug-non-zts-20160303"
	}
	if strings.HasPrefix(version, "7.0") {
		return "no-debug-non-zts-20151012"
	}
	if strings.HasPrefix(version, "5.6") {
		return "no-debug-non-zts-20131226"
	}
	return ""
}

func RestartPHPRuntime() {
	runtimes, err := runtimeRepo.List(repo.WithByType(constant.RuntimePHP))
	if err != nil {
		return
	}
	websiteDir, _ := settingRepo.GetValueByKey("WEBSITE_DIR")
	for _, runtime := range runtimes {
		envs, err := gotenv.Unmarshal(runtime.Env)
		if err != nil {
			global.LOG.Warningf("restart php runtime failed %v", err)
			continue
		}
		envs["PANEL_WEBSITE_DIR"] = websiteDir
		if err = gotenv.Write(envs, runtime.GetEnvPath()); err != nil {
			global.LOG.Warningf("restart php runtime failed %v", err)
			continue
		}
		go func() {
			_ = restartRuntime(&runtime)
		}()
	}
}

func handleRuntimeDTO(res *response.RuntimeDTO, runtime model.Runtime) error {
	res.Params = make(map[string]interface{})
	envs, err := gotenv.Unmarshal(runtime.Env)
	if err != nil {
		return err
	}
	res.RuntimeResourceLimits = runtimeLimitsForDisplay(runtime.Name, envs)
	for k, v := range envs {
		if isComposePortEnvKey(k) || k == constant.CPUS || k == constant.MemoryLimit {
			continue
		} else {
			res.Params[k] = v
		}
	}
	res.ExposedPorts, err = loadComposeExposedPortsFromEnv(envs, "", true)
	if err != nil {
		return err
	}
	if v, ok := envs["CONTAINER_PACKAGE_URL"]; ok {
		res.Source = v
	}
	composeByte, err := files.NewFileOp().GetContent(runtime.GetComposePath())
	if err != nil {
		return err
	}
	targetContainer := runtimeTargetContainerName(envs, runtime.ContainerName)
	res.Environments, err = getDockerComposeEnvironments(composeByte, targetContainer)
	if err != nil {
		return err
	}
	volumes, err := getDockerComposeVolumes(composeByte, targetContainer)
	if err != nil {
		return err
	}

	res.ExtraHosts, err = getDockerComposeExtraHosts(composeByte, targetContainer)
	if err != nil {
		return err
	}

	defaultVolumes := make(map[string]string)
	switch runtime.Type {
	case constant.RuntimeNode, constant.RuntimeJava, constant.RuntimePython, constant.RuntimeDotNet:
		defaultVolumes = constant.RuntimeDefaultVolumes
	case constant.RuntimeGo:
		defaultVolumes = constant.GoDefaultVolumes
	case constant.RuntimePHP:
		defaultVolumes = constant.PHPDefaultVolumes
	}
	for _, volume := range volumes {
		exist := false
		for key, value := range defaultVolumes {
			if key == volume.Source && value == volume.Target {
				exist = true
				break
			}
		}
		if !exist {
			res.Volumes = append(res.Volumes, volume)
		}
	}
	return nil
}

func handlePHPDir(runtime model.Runtime) {
	fileOp := files.NewFileOp()
	dirs := []string{
		path.Join(runtime.GetPath(), "conf"),
		path.Join(runtime.GetPath(), "extensions"),
		path.Join(runtime.GetPath(), "composer"),
		path.Join(runtime.GetPath(), "log"),
	}
	for _, dir := range dirs {
		_ = fileOp.ChmodR(dir, 0755, true)
		_ = fileOp.ChownR(dir, strconv.Itoa(1000), strconv.Itoa(1000), true)
	}
}

func HandleOldPHPRuntime() {
	runtimes, _ := runtimeRepo.List(repo.WithByType(constant.RuntimePHP))
	if len(runtimes) == 0 {
		return
	}
	fileOp := files.NewFileOp()
	for _, runtime := range runtimes {
		composePtah := runtime.GetComposePath()
		composeBytes, _ := fileOp.GetContent(composePtah)
		composeContent := strings.ReplaceAll(string(composeBytes), "./conf:/usr/local/etc/php", "./conf/php.ini:/usr/local/etc/php/php.ini")
		composeContent = strings.ReplaceAll(composeContent, "./conf/php-fpm.conf:/usr/local/etc/php-fpm.d/www.conf", "./conf/php-fpm.conf:/usr/local/etc/php-fpm.conf")
		composeContent = strings.ReplaceAll(composeContent, "./extensions:${EXTENSION_DIR}", "./extensions:/usr/local/lib/php/extensions")
		_ = fileOp.WriteFile(composePtah, strings.NewReader(composeContent), constant.DirPerm)
		_ = fileOp.WriteFile(runtime.GetFPMPath(), bytes.NewReader(nginx_conf.GetWebsiteFile("php-fpm.conf")), constant.DirPerm)
		supervisorConfigPath := path.Join(runtime.GetPath(), "supervisor", "supervisor.d", "php-fpm.ini")
		supervisorConfigBytes, _ := fileOp.GetContent(supervisorConfigPath)
		if !strings.Contains(string(supervisorConfigBytes), "nodaemonize") {
			newConfigContent := strings.ReplaceAll(string(supervisorConfigBytes), "command=php-fpm", "command=php-fpm --nodaemonize")
			_ = fileOp.WriteFile(supervisorConfigPath, bytes.NewReader([]byte(newConfigContent)), constant.DirPerm)
		}
		go func() {
			_ = restartRuntime(&runtime)
		}()
	}
}

func getOperation(operate, pkgManager string) string {
	operations := map[string][2]string{
		constant.RuntimeInstall:   {"install", "add"},
		constant.RuntimeUninstall: {"uninstall", "remove"},
		constant.RuntimeUpdate:    {"update", "upgrade"},
	}

	ops := operations[operate]
	if pkgManager == constant.RuntimeNpm {
		return ops[0]
	}
	return ops[1]
}

func handleRuntimeDetailID(runtime model.Runtime) (uint, uint) {
	app, _ := appRepo.GetFirst(appRepo.WithKey(runtime.Type))
	if app.ID == 0 {
		return 0, 0
	}
	appDetail, _ := appDetailRepo.GetFirst(appDetailRepo.WithVersion(runtime.Version), appDetailRepo.WithAppId(app.ID))
	if appDetail.ID == 0 {
		return 0, 0
	}
	runtime.AppDetailID = appDetail.ID
	_ = runtimeRepo.Save(&runtime)
	return app.ID, appDetail.ID
}
