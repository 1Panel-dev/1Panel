package service

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/joho/godotenv"
	"gopkg.in/yaml.v3"
)

func appWeight(value any, min, max int) *int {
	n, err := strconv.Atoi(fmt.Sprint(value))
	if err != nil || n < min || n > max {
		return nil
	}
	return &n
}

func syncUpgradeWeights(install *model.AppInstall, original []byte) error {
	live, err := godotenv.UnmarshalBytes(original)
	if err != nil {
		return err
	}
	envs, err := parseAppInstallEnv(install.Env)
	if err != nil {
		return err
	}
	changed := false
	for _, key := range []string{constant.AppCPUShares, constant.AppBlkioWeight} {
		value, exists := live[key]
		if (!exists && envs[key] == nil) || (exists && envs[key] == value) {
			continue
		}
		changed = true
		if exists {
			envs[key] = value
		} else {
			delete(envs, key)
		}
	}
	if !changed {
		return nil
	}
	content, err := json.Marshal(envs)
	if err != nil {
		return err
	}
	install.Env = string(content)
	return nil
}

func prepareAppWeightUpdate(req *request.AppInstalledUpdate, env map[string]string) {
	for _, key := range []string{constant.AppCPUShares, constant.AppBlkioWeight} {
		delete(req.Params, key)
		if value, ok := env[key]; ok && req.Advanced && !req.SkipComposeCommonConfig {
			req.Params[key] = value
		}
	}
}

func mergeAppUpdateEnv(req request.AppInstalledUpdate, env map[string]string) {
	MergeAppEnvironment(req.Params, env)
	if !req.Advanced || req.SkipComposeCommonConfig {
		return
	}
	if req.CPUShares != nil && *req.CPUShares == 0 {
		delete(env, constant.AppCPUShares)
	}
	if req.BlkioWeight != nil && *req.BlkioWeight == 0 {
		delete(env, constant.AppBlkioWeight)
	}
}

func applyAppWeights(service map[string]any, config request.AppContainerConfig, params map[string]any) error {
	if n := config.CPUShares; n != nil && *n != 0 && (*n < 2 || *n > 262144) {
		return buserr.WithDetail("ErrInvalidParams", "cpuShares", nil)
	}
	if n := config.BlkioWeight; n != nil && *n != 0 && (*n < 10 || *n > 1000) {
		return buserr.WithDetail("ErrInvalidParams", "blkioWeight", nil)
	}
	if n := config.CPUShares; n != nil {
		if *n != 0 {
			params[constant.AppCPUShares] = strconv.Itoa(*n)
			service["cpu_shares"] = *n
		} else if params[constant.AppCPUShares] != nil {
			delete(params, constant.AppCPUShares)
			delete(service, "cpu_shares")
		}
	}
	if n := config.BlkioWeight; n != nil {
		if *n != 0 {
			params[constant.AppBlkioWeight] = strconv.Itoa(*n)
			return setAppBlkioWeight(service, *n)
		}
		if params[constant.AppBlkioWeight] != nil {
			delete(params, constant.AppBlkioWeight)
			if blk, ok := service["blkio_config"].(map[string]any); ok {
				delete(blk, "weight")
				if len(blk) == 0 {
					delete(service, "blkio_config")
				}
			}
		}
	}
	return nil
}

func setAppBlkioWeight(service map[string]any, weight any) error {
	if service["blkio_config"] == nil {
		service["blkio_config"] = map[string]any{}
	}
	blk, ok := service["blkio_config"].(map[string]any)
	if !ok {
		return buserr.New("ErrFileParse")
	}
	blk["weight"] = weight
	return nil
}

func inheritAppWeights(install model.AppInstall, service, old map[string]any) error {
	if install.Name != "" {
		if content, err := os.ReadFile(install.GetComposePath()); err == nil && string(content) != install.DockerCompose {
			var live struct {
				Services map[string]map[string]any `yaml:"services"`
			}
			if yaml.Unmarshal(content, &live) == nil && live.Services[install.ServiceName] != nil {
				old = live.Services[install.ServiceName]
			}
		}
	}
	if cpu := old["cpu_shares"]; service["cpu_shares"] == nil && cpu != nil {
		service["cpu_shares"] = cpu
	}
	blk, _ := service["blkio_config"].(map[string]any)
	oldBlk, _ := old["blkio_config"].(map[string]any)
	if weight := oldBlk["weight"]; blk["weight"] == nil && weight != nil {
		return setAppBlkioWeight(service, weight)
	}
	return nil
}
