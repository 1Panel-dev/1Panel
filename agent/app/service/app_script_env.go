package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/1Panel-dev/1Panel/agent/utils/env"
	"github.com/compose-spec/compose-go/v2/template"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/joho/godotenv"
	"golang.org/x/sys/unix"
	"gopkg.in/yaml.v3"
)

func isSensitiveAppEnvKey(key string) bool {
	key = strings.ToUpper(key)
	for _, marker := range []string{
		"PASSWORD", "PASSWD", "_PWD", "SECRET", "TOKEN", "API_KEY", "APIKEY", "PRIVATE_KEY",
		"COOKIE", "ACCESS_KEY", "CREDENTIAL", "DATABASE_URL", "DSN", "_AUTH",
	} {
		if strings.Contains(key, marker) {
			return true
		}
	}
	return key == "AUTH" || key == "PWD" || key == "PASS" || strings.HasSuffix(key, "_PASS")
}

func readAppEnv(filename string) ([]byte, error) {
	const maxSize = 4 << 20
	f, err := os.OpenFile(filename, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("application .env must be a regular file")
	}
	content, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return nil, err
	}
	if len(content) > maxSize {
		return nil, errors.New("application .env exceeds 4 MiB")
	}
	return content, nil
}

func readAppEnvDefaults(filename string) (map[string]string, error) {
	data, err := readAppEnv(filename)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	values, err := godotenv.UnmarshalBytes(data)
	if err != nil {
		return nil, errors.New("invalid application .env")
	}
	return values, nil
}

func marshalAppEnv(values map[string]string) ([]byte, error) {
	content, err := env.MarshalWithOrder(values, nil)
	if err != nil {
		return nil, err
	}
	if content != "" {
		content += "\n"
	}
	return []byte(content), nil
}

func syncScriptEnv(install *model.AppInstall, before, after []byte) error {
	if bytes.Equal(before, after) {
		return nil
	}
	old, err := godotenv.UnmarshalBytes(before)
	if err != nil {
		return errors.New("invalid .env before application script")
	}
	current, err := godotenv.UnmarshalBytes(after)
	if err != nil {
		return errors.New("invalid .env after application script")
	}
	values, err := parseAppInstallEnv(install.Env)
	if err != nil {
		return err
	}
	if len(old) != 0 && len(current) == 0 {
		return errors.New("application script cleared .env")
	}
	for key := range old {
		if _, ok := current[key]; !ok {
			delete(values, key)
		}
	}
	for key, value := range current {
		if prev, ok := old[key]; ok && prev == value {
			continue
		}
		if _, saved := values[key]; !saved && isSensitiveAppEnvKey(key) {
			continue
		}
		values[key] = value
	}
	content, err := json.Marshal(values)
	if err != nil {
		return err
	}
	install.Env = string(content)
	return nil
}

func appScriptExists(dir, name string) (bool, error) {
	scripts := path.Join(dir, "scripts")
	info, err := os.Lstat(scripts)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, errors.New("application scripts must be a directory")
	}
	info, err = os.Lstat(path.Join(scripts, name))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("%s must be a regular file", name)
	}
	return true, nil
}

func runInstallInit(t *task.Task, install *model.AppInstall) error {
	ok, err := appScriptExists(install.GetPath(), "init.sh")
	if err != nil || !ok {
		return err
	}
	before, err := readAppEnv(install.GetEnvPath())
	if err != nil {
		return err
	}
	previous := install.Env
	if _, err := runEnvScript(t, install, "init", before); err != nil {
		return err
	}
	if previous == install.Env {
		return nil
	}
	return appInstallRepo.BatchUpdateBy(map[string]interface{}{"env": install.Env}, repo.WithByID(install.ID))
}

func upgradeImageVariables(compose string) (map[string]bool, map[string]bool, error) {
	var raw struct {
		Services map[string]struct {
			Image string `yaml:"image"`
			Build any    `yaml:"build"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(compose), &raw); err != nil {
		return nil, nil, err
	}
	services, keys := map[string]bool{}, map[string]bool{}
	for name, service := range raw.Services {
		for key := range template.ExtractVariables(map[string]any{"image": service.Image}, nil) {
			if isSensitiveAppEnvKey(key) {
				return nil, nil, errors.New("compose image must not reference a credential variable")
			}
			if service.Build == nil {
				services[name] = true
				keys[key] = true
			}
		}
	}
	return services, keys, nil
}

func (u *appUpgradeContext) validatePendingImages() (*types.Project, error) {
	var doc struct {
		Services map[string]map[string]any `yaml:"services"`
		Other    map[string]any            `yaml:",inline"`
	}
	if err := yaml.Unmarshal([]byte(u.candidate.DockerCompose), &doc); err != nil {
		return nil, err
	}
	for name := range u.deferredImages {
		doc.Services[name]["image"] = "scratch"
	}
	content, err := yaml.Marshal(doc)
	if err != nil {
		return nil, err
	}
	project, err := docker.GetComposeProject(u.original.Name, u.stageDir, content, u.envContent, false)
	if err != nil {
		return nil, errors.New("invalid Compose configuration while preparing upgrade")
	}
	for _, services := range []types.Services{project.Services, project.DisabledServices} {
		for name, service := range services {
			if u.deferredImages[name] {
				service.Image = ""
				services[name] = service
			}
		}
	}
	return project, nil
}

func runEnvScript(t *task.Task, install *model.AppInstall, operation string, before []byte) ([]byte, error) {
	if err := runScript(t, install, operation); err != nil {
		return nil, err
	}
	content, err := readAppEnv(install.GetEnvPath())
	if err != nil {
		return nil, err
	}
	if err := syncScriptEnv(install, before, content); err != nil {
		return nil, err
	}
	if err := writeUpgradeFile(install.GetEnvPath(), content, 0600); err != nil {
		return nil, err
	}
	return content, nil
}

func (u *appUpgradeContext) runUpgradeScript(t *task.Task) ([]string, error) {
	before := u.envContent
	content, err := runEnvScript(t, &u.candidate, "upgrade", before)
	if err != nil {
		return nil, err
	}
	u.envContent = content
	if len(u.deferredImages) == 0 && bytes.Equal(before, content) {
		return nil, nil
	}
	project, err := docker.GetComposeProject(u.original.Name, u.original.GetPath(), []byte(u.candidate.DockerCompose), content, false)
	if err != nil {
		return nil, errors.New("invalid Compose configuration after upgrade script")
	}
	prepared := make(map[string]bool, len(u.preparedImages))
	for name, image := range u.preparedImages {
		prepared[image] = true
		if service, ok := project.Services[name]; !ok || service.Image != image {
			return nil, fmt.Errorf("upgrade script changed the prepared image for service %s", name)
		}
	}
	var images []string
	for name, service := range project.Services {
		if _, ok := u.preparedImages[name]; ok {
			continue
		}
		if !u.deferredImages[name] || service.Image == "" {
			return nil, fmt.Errorf("unexpected or missing image for service %s", name)
		}
		if !prepared[service.Image] {
			images = append(images, service.Image)
		}
	}
	return images, nil
}
