package compose

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/i18n"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"gopkg.in/yaml.v3"
)

func checkCmd() error {
	if global.CONF.DockerConfig.Command == "" {
		dockerComposeCmd := common.GetDockerComposeCommand()
		if dockerComposeCmd == "" {
			return buserr.New("ErrDockerComposeCmdNotFound")
		}
		global.CONF.DockerConfig.Command = dockerComposeCmd
	}
	return nil
}

func getComposeBaseCmd() (string, []string) {
	cmdStr := strings.TrimSpace(global.CONF.DockerConfig.Command)
	parts := strings.Fields(cmdStr)
	if len(parts) == 0 {
		return "", nil
	}
	return parts[0], parts[1:]
}

func Up(filePath string, projectName ...string) (string, error) {
	if err := checkCmd(); err != nil {
		return "", err
	}
	base, extra := getComposeBaseCmd()
	args := appendProjectName(append([]string(nil), extra...), projectName)
	args = append(args, upArgs(filePath, false)...)
	return cmd.NewCommandMgr(cmd.WithTimeout(20*time.Minute)).RunWithStdout(base, args...)
}

func UpWithoutBuild(filePath string, projectName ...string) (string, error) {
	return upWithoutBuild(filePath, false, projectName...)
}

func UpWithLocalImage(filePath string, projectName ...string) (string, error) {
	return upWithoutBuild(filePath, true, projectName...)
}

func SupportsUpPullPolicy(ctx context.Context) bool {
	if err := checkCmd(); err != nil {
		return false
	}
	base, extra := getComposeBaseCmd()
	args := append(append([]string(nil), extra...), "up", "--help")
	output, err := cmd.NewCommandMgr(cmd.WithContext(ctx), cmd.WithTimeout(5*time.Second)).RunWithStdout(base, args...)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "--pull" && fields[1] == "string" {
			return true
		}
	}
	return false
}

func upWithoutBuild(filePath string, localImageOnly bool, projectName ...string) (string, error) {
	if err := checkCmd(); err != nil {
		return "", err
	}
	base, extra := getComposeBaseCmd()
	args := appendProjectName(append([]string(nil), extra...), projectName)
	args = append(args, upArgs(filePath, true)...)
	if localImageOnly {
		args = append(args, "--pull", "never")
	}
	return cmd.NewCommandMgr(cmd.WithTimeout(20*time.Minute)).RunWithStdout(base, args...)
}

func upArgs(filePath string, withoutBuild bool) []string {
	args := loadFiles(filePath)
	args = append(args, "up", "-d")
	if withoutBuild {
		args = append(args, "--no-build")
	}
	return args
}

func UpWithTask(filePath string, task *task.Task, forcePull bool, projectName ...string) error {
	if err := PullComposeImages(filePath, forcePull, task, projectName...); err != nil {
		return err
	}
	base, extra := getComposeBaseCmd()
	args := appendProjectName(append([]string(nil), extra...), projectName)
	args = append(args, upArgs(filePath, false)...)
	return cmd.NewCommandMgr(cmd.WithTask(*task), cmd.WithTimeout(20*time.Minute)).Run(base, args...)
}

func BuildWithTask(filePath, projectName string, task *task.Task) error {
	if err := checkCmd(); err != nil {
		return err
	}
	base, extra := getComposeBaseCmd()
	args := append([]string(nil), extra...)
	if projectName != "" {
		args = append(args, "--project-name", projectName)
	}
	args = append(args, loadFiles(filePath)...)
	args = append(args, "build")
	return cmd.NewCommandMgr(cmd.WithTask(*task), cmd.WithTimeout(120*time.Minute)).Run(base, args...)
}

func PullComposeImages(filePath string, forcePull bool, task *task.Task, projectName ...string) error {
	return pullComposeImages(filePath, forcePull, task, projectName...)
}

func pullComposeImages(filePath string, forcePull bool, task *task.Task, projectName ...string) error {
	images, err := GetComposeImages(filePath, projectName...)
	if err != nil {
		return err
	}
	dockerCLi, err := docker.NewClient()
	if err != nil {
		return err
	}
	defer dockerCLi.Close()
	for _, image := range images {
		if !forcePull {
			if exist, _ := dockerCLi.ImageExists(image); exist {
				if task != nil {
					task.Log(i18n.GetMsgByKey("UseExistImage"))
				}
				continue
			}
		}

		if task != nil {
			task.Log(i18n.GetWithName("PullImageStart", image))
		}
		pullErr := error(nil)
		if task != nil {
			pullErr = dockerCLi.PullImageWithProcess(task, image)
		} else {
			pullErr = docker.PullImage(image)
		}
		if pullErr != nil {
			errMsg := ""
			errOur := pullErr.Error()
			if errOur != "" {
				if strings.Contains(errOur, "no such host") {
					errMsg = i18n.GetMsgByKey("ErrNoSuchHost") + ":"
				}
				if strings.Contains(errOur, "Error response from daemon") {
					errMsg = i18n.GetMsgByKey("PullImageTimeout") + ":"
				}
			}
			message := errMsg + errOur
			installErr := errors.New(message)
			if task != nil {
				task.LogFailedWithErr(i18n.GetMsgByKey("PullImage"), installErr)
			}
			if exist, _ := dockerCLi.ImageExists(image); !exist {
				return installErr
			}
			if task != nil {
				task.Log(i18n.GetMsgByKey("UseExistImage"))
			}
		} else if task != nil {
			task.Log(i18n.GetMsgByKey("PullImageSuccess"))
		}
	}

	return nil
}

func GetComposeImages(filePath string, projectName ...string) ([]string, error) {
	images, err := getComposeImagesByCommand(filePath, projectName...)
	if err == nil {
		return images, nil
	}
	if strings.Contains(filePath, ",") {
		return nil, err
	}

	content, readErr := os.ReadFile(filePath)
	if readErr != nil {
		return nil, readErr
	}
	env, _ := os.ReadFile(path.Join(path.Dir(filePath), ".env"))
	images, parseErr := docker.GetImagesFromDockerCompose(env, content)
	if parseErr != nil {
		return nil, fmt.Errorf("get compose images failed, cmd err: %v, parse err: %v", err, parseErr)
	}
	return images, nil
}

func getComposeImagesByCommand(filePath string, projectName ...string) ([]string, error) {
	if err := checkCmd(); err != nil {
		return nil, err
	}
	base, extra := getComposeBaseCmd()
	args := appendProjectName(append([]string(nil), extra...), projectName)
	args = append(args, loadFiles(filePath)...)
	args = append(args, "config", "--format", "json", "--no-normalize")
	stdout, err := cmd.NewCommandMgr(cmd.WithTimeout(5*time.Minute)).
		RunWithStdout(base, args...)
	if err != nil {
		return nil, fmt.Errorf("run compose config --format json --no-normalize failed, std: %s, err: %v", stdout, err)
	}

	var composeConfig struct {
		Services map[string]struct {
			Image string `json:"image"`
		} `json:"services"`
	}
	if err = json.Unmarshal([]byte(stdout), &composeConfig); err != nil {
		return nil, fmt.Errorf("parse compose config json failed, std: %s, err: %v", stdout, err)
	}

	var images []string
	seen := make(map[string]struct{})
	for _, service := range composeConfig.Services {
		image := strings.TrimSpace(service.Image)
		if image == "" {
			continue
		}
		if _, ok := seen[image]; ok {
			continue
		}
		seen[image] = struct{}{}
		images = append(images, image)
	}
	if len(images) == 0 {
		return nil, errors.New("no images found from compose config json")
	}
	return images, nil
}

func Down(filePath string, projectName ...string) (string, error) {
	if err := checkCmd(); err != nil {
		return "", err
	}
	base, extra := getComposeBaseCmd()
	args := appendProjectName(append([]string(nil), extra...), projectName)
	args = append(args, loadFiles(filePath)...)
	args = append(args, "down", "--remove-orphans")
	return cmd.NewCommandMgr(cmd.WithTimeout(20*time.Minute)).RunWithStdout(base, args...)
}

func Stop(filePath string, projectName ...string) (string, error) {
	if err := checkCmd(); err != nil {
		return "", err
	}
	base, extra := getComposeBaseCmd()
	args := appendProjectName(append([]string(nil), extra...), projectName)
	args = append(args, loadFiles(filePath)...)
	args = append(args, "stop")
	return cmd.NewCommandMgr(cmd.WithTimeout(20*time.Minute)).RunWithStdout(base, args...)
}

func Restart(filePath string, projectName ...string) (string, error) {
	if err := checkCmd(); err != nil {
		return "", err
	}
	base, extra := getComposeBaseCmd()
	args := appendProjectName(append([]string(nil), extra...), projectName)
	args = append(args, loadFiles(filePath)...)
	args = append(args, "restart")
	return cmd.NewCommandMgr(cmd.WithTimeout(20*time.Minute)).RunWithStdout(base, args...)
}

func Operate(filePath, operation string, projectName ...string) (string, error) {
	if err := checkCmd(); err != nil {
		return "", err
	}
	base, extra := getComposeBaseCmd()
	args := appendProjectName(append([]string(nil), extra...), projectName)
	args = append(args, loadFiles(filePath)...)
	args = append(args, operation)
	return cmd.NewCommandMgr(cmd.WithTimeout(20*time.Minute)).RunWithStdout(base, args...)
}

func LifecycleWithTask(filePath, operation string, t *task.Task, redact func(string) string) error {
	if err := checkCmd(); err != nil {
		return err
	}
	base, extra := getComposeBaseCmd()
	args := append(extra, loadFiles(filePath)...)
	switch operation {
	case "up":
		args = append(args, "up", "-d")
	case "down":
		args = append(args, "down", "--remove-orphans")
	case "restart", "stop":
		args = append(args, operation)
	default:
		return buserr.New("ErrInvalidParams")
	}
	stdout := lifecycleTaskOutput{log: t.Log, redact: redact}
	stderr := lifecycleTaskOutput{log: t.Log, redact: redact}
	err := cmd.NewCommandMgr(cmd.WithContext(t.TaskCtx), cmd.WithTimeout(20*time.Minute)).RunWithWriters(&stdout, &stderr, base, args...)
	if err == nil {
		stdout.flush()
		stderr.flush()
	}
	if err != nil {
		line := stderr.lastSkipped
		if line == "" {
			line = stdout.lastSkipped
		}
		if line != "" {
			t.Log(line)
		}
	}
	return err
}

type lifecycleTaskOutput struct {
	log         func(string)
	redact      func(string) string
	line        []byte
	discard     bool
	written     int
	lastSkipped string
}

func (writer *lifecycleTaskOutput) Write(data []byte) (int, error) {
	size := len(data)
	for len(data) > 0 {
		line, rest, end := bytes.Cut(data, []byte{'\n'})
		if len(writer.line)+len(line) > 4<<10 {
			writer.discard = true
		}
		if !writer.discard {
			writer.line = append(writer.line, line...)
		}
		if end {
			writer.flush()
		}
		data = rest
	}
	return size, nil
}

func (writer *lifecycleTaskOutput) flush() {
	if !writer.discard {
		if line := strings.TrimSpace(writer.redact(string(writer.line))); line != "" {
			if writer.lastSkipped == "" && writer.written+len(line)+1 <= 32<<10 {
				writer.log(line)
				writer.written += len(line) + 1
			} else {
				writer.lastSkipped = line
			}
		}
	}
	writer.line = writer.line[:0]
	writer.discard = false
}

var unsupportedConfigFlag = regexp.MustCompile(`(?im)^\s*(?:error:\s*)?(?:unknown flag|no such option|unrecognized (?:option|arguments?)|flag provided but not defined):?\s+['"]?--?(?:format|no-normalize)(?:['"\s:]|$)`)

func RebuildPullImages(parent context.Context, filePath, projectName string) ([]string, error) {
	if err := checkCmd(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	base, args := getComposeBaseCmd()
	args = appendProjectName(args, []string{projectName})
	args = append(args, loadFiles(filePath)...)
	args = append(args, "config")
	var stdout, stderr bytes.Buffer
	run := func(flags ...string) error {
		stdout.Reset()
		stderr.Reset()
		return cmd.NewCommandMgr(cmd.WithContext(ctx)).RunWithWriters(&stdout, &stderr, base, append(args, flags...)...)
	}
	decode := json.Unmarshal
	err := run("--format", "json", "--no-normalize")
	if err != nil && ctx.Err() == nil && unsupportedConfigFlag.Match(stderr.Bytes()) {
		decode = yaml.Unmarshal
		err = run()
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("compose config failed: %w", err)
	}
	var config struct {
		Services map[string]struct {
			Image string `json:"image" yaml:"image"`
			Build any    `json:"build" yaml:"build"`
		} `json:"services" yaml:"services"`
	}
	if err := decode(stdout.Bytes(), &config); err != nil || config.Services == nil {
		return nil, errors.New("invalid compose config output")
	}
	// A service without build can share another service's locally built image.
	skip := map[string]bool{"": true}
	for _, service := range config.Services {
		if service.Build != nil {
			skip[strings.TrimSpace(service.Image)] = true
		}
	}
	var images []string
	for _, service := range config.Services {
		image := strings.TrimSpace(service.Image)
		if !skip[image] {
			images = append(images, image)
			skip[image] = true
		}
	}
	slices.Sort(images)
	return images, nil
}

func UpWithBuild(ctx context.Context, filePath, projectName string, log func(string)) error {
	if err := checkCmd(); err != nil {
		return err
	}
	base, args := getComposeBaseCmd()
	args = appendProjectName(args, []string{projectName})
	args = append(args, upArgs(filePath, false)...)
	args = append(args, "--build")
	stdout, stderr := buildOutput{log: log}, buildOutput{log: log}
	err := cmd.NewCommandMgr(cmd.WithContext(ctx)).RunWithWriters(&stdout, &stderr, base, args...)
	stdout.flush()
	stderr.flush()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("compose up --build failed: %w: %s", err, strings.TrimSpace(stdout.tail.String()+stderr.tail.String()))
	}
	return nil
}

const buildTailSize = 16 << 10

type buildOutput struct {
	log  func(string)
	line []byte
	tail bytes.Buffer
}

func (w *buildOutput) Write(p []byte) (int, error) {
	size := len(p)
	w.tail.Write(p[max(0, size-buildTailSize):])
	if excess := w.tail.Len() - buildTailSize; excess > 0 {
		w.tail.Next(excess)
	}
	for len(p) > 0 {
		part, rest, newline := bytes.Cut(p, []byte{'\n'})
		for len(part) > 0 {
			n := min(len(part), buildTailSize-len(w.line))
			w.line = append(w.line, part[:n]...)
			part = part[n:]
			if len(w.line) == buildTailSize {
				w.flush()
			}
		}
		if newline {
			w.flush()
		}
		p = rest
	}
	return size, nil
}

func (w *buildOutput) flush() {
	if len(w.line) > 0 {
		w.log(string(w.line))
		w.line = w.line[:0]
	}
}

func DownAndUp(filePath string, projectName ...string) (string, error) {
	if err := checkCmd(); err != nil {
		return "", err
	}
	cmdMgr := cmd.NewCommandMgr(cmd.WithTimeout(20 * time.Minute))
	base, extra := getComposeBaseCmd()
	argsDown := appendProjectName(append([]string(nil), extra...), projectName)
	argsDown = append(argsDown, loadFiles(filePath)...)
	argsDown = append(argsDown, "down")
	stdout, err := cmdMgr.RunWithStdout(base, argsDown...)
	if err != nil {
		return stdout, err
	}
	argsUp := appendProjectName(append([]string(nil), extra...), projectName)
	argsUp = append(argsUp, loadFiles(filePath)...)
	argsUp = append(argsUp, "up", "-d")
	stdout, err = cmdMgr.RunWithStdout(base, argsUp...)
	return stdout, err
}

func appendProjectName(args []string, projectName []string) []string {
	if len(projectName) > 0 && strings.TrimSpace(projectName[0]) != "" {
		args = append(args, "--project-name", projectName[0])
	}
	return args
}

func loadFiles(filePath string) []string {
	var fileItem []string
	for _, item := range strings.Split(filePath, ",") {
		if len(item) != 0 {
			fileItem = append(fileItem, "-f", item)
		}
	}
	return fileItem
}
