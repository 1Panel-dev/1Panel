package service

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/utils/ai_tools/vllm"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
	"github.com/1Panel-dev/1Panel/agent/utils/xpack"
	"github.com/compose-spec/compose-go/v2/template"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/distribution/reference"
	"gopkg.in/yaml.v3"
)

const (
	vllmAppKeyForUpgrade = "vllm"
	vllmImageEnvKey      = "IMAGE"
	vllmGB10ImageEnvKey  = "DSPARK_VLLM_IMAGE"
	vllmImageTypeNvidia  = "nvidia"
	vllmImageTypeIntel   = "intel"
	vllmImageTypeAscend  = "ascend"
)

func isVllmProOnlyVersion(appKey, version string) bool {
	return strings.EqualFold(strings.TrimSpace(appKey), vllmAppKeyForUpgrade) &&
		vllm.IsGB10Version(version)
}

func canAccessVllmVersion(appKey, version string) bool {
	return !isVllmProOnlyVersion(appKey, version) || xpack.MultiNodeProvider.IsXpack()
}

func checkVllmVersionAccess(appKey, version string) error {
	if !canAccessVllmVersion(appKey, version) {
		return buserr.New("ErrVllmGB10ProOnly")
	}
	return nil
}

func resolveVllmVersionFamily(version, image string) string {
	normalizedVersion := strings.ToLower(strings.TrimSpace(version))
	if strings.HasPrefix(normalizedVersion, vllmImageTypeIntel+"-") {
		return vllmImageTypeIntel
	}
	if strings.HasPrefix(normalizedVersion, vllmImageTypeAscend+"-") {
		return vllmImageTypeAscend
	}
	if strings.HasPrefix(normalizedVersion, vllmImageTypeNvidia+"-") {
		return vllmImageTypeNvidia
	}
	normalizedImage := strings.ToLower(strings.TrimSpace(image))
	if strings.Contains(normalizedImage, "intel/") || strings.Contains(normalizedImage, "llm-scaler-vllm") {
		return vllmImageTypeIntel
	}
	if strings.Contains(normalizedImage, "ascend/") || strings.Contains(normalizedImage, "vllm-ascend") {
		return vllmImageTypeAscend
	}
	return vllmImageTypeNvidia
}

func trimVllmVersionFamily(version string) string {
	trimmed := strings.TrimSpace(version)
	normalized := strings.ToLower(trimmed)
	for _, family := range []string{vllmImageTypeNvidia, vllmImageTypeIntel, vllmImageTypeAscend} {
		prefix := family + "-"
		if strings.HasPrefix(normalized, prefix) {
			return strings.TrimSpace(trimmed[len(prefix):])
		}
	}
	return trimmed
}

func isQwen38V030Version(version string) bool {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(version)), "nvidia-") == "0.30.0-optimized-for-2-gb10-qwen3.8-flash-next-nvfp4"
}

func isVllmUpgradeVersionAllowed(currentVersion, targetVersion, currentImage string) bool {
	if isQwen38V030Version(currentVersion) {
		return false
	}
	if trimVllmVersionFamily(currentVersion) == "qwen4" || trimVllmVersionFamily(targetVersion) == "qwen4" {
		return false
	}
	currentFamily := resolveVllmVersionFamily(currentVersion, currentImage)
	targetFamily := resolveVllmVersionFamily(targetVersion, "")
	_, currentSuffix := splitVllmVersion(currentVersion)
	_, targetSuffix := splitVllmVersion(targetVersion)
	return currentFamily == targetFamily && currentSuffix == targetSuffix
}

func splitVllmVersion(version string) (string, string) {
	trimmed := trimVllmVersionFamily(version)
	number, suffix, _ := strings.Cut(trimmed, "-")
	rest, ok := strings.CutPrefix(suffix, "b")
	if ok && rest != "" && strings.Trim(rest, "0123456789.") == "" {
		return trimmed, ""
	}
	return number, suffix
}

func hasVllmVersionFamilyPrefix(version string) bool {
	normalized := strings.ToLower(strings.TrimSpace(version))
	return strings.HasPrefix(normalized, vllmImageTypeNvidia+"-") ||
		strings.HasPrefix(normalized, vllmImageTypeIntel+"-") ||
		strings.HasPrefix(normalized, vllmImageTypeAscend+"-")
}

func isVllmUpgradeCandidate(currentVersion, targetVersion, currentImage string) bool {
	if strings.TrimSpace(currentVersion) == "latest" || strings.TrimSpace(currentVersion) == strings.TrimSpace(targetVersion) {
		return false
	}
	if !isVllmUpgradeVersionAllowed(currentVersion, targetVersion, currentImage) {
		return false
	}
	currentNumber, _ := splitVllmVersion(currentVersion)
	targetNumber, _ := splitVllmVersion(targetVersion)
	if common.CompareVersion(targetNumber, currentNumber) {
		return true
	}
	return !hasVllmVersionFamilyPrefix(currentVersion) &&
		resolveVllmVersionFamily(targetVersion, "") == vllmImageTypeNvidia &&
		trimVllmVersionFamily(currentVersion) == trimVllmVersionFamily(targetVersion)
}

func resolveVllmUpgradeImage(compose []byte, serviceName string, defaults types.Mapping, prefix string) (string, error) {
	var doc struct {
		Services map[string]struct{ Image string }
	}
	if err := yaml.Unmarshal(compose, &doc); err != nil {
		return "", err
	}
	if len(doc.Services) == 1 {
		for name := range doc.Services {
			serviceName = name
		}
	}
	image, err := template.Substitute(doc.Services[serviceName].Image, defaults.Resolve)
	if err != nil {
		return "", err
	}
	if _, err := reference.ParseNormalizedNamed(image); err != nil {
		return "", fmt.Errorf("invalid vLLM target image %q: %w", image, err)
	}
	if prefix != "" {
		image = strings.TrimRight(prefix, "/") + "/" + path.Base(image)
		if _, err := reference.ParseNormalizedNamed(image); err != nil {
			return "", fmt.Errorf("invalid prefixed vLLM image %q: %w", image, err)
		}
	}
	return image, nil
}

func loadVllmImageFromEnv(raw string) string {
	envs := make(map[string]interface{})
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	if err := json.Unmarshal([]byte(raw), &envs); err != nil {
		return ""
	}
	if image, ok := envs[vllmImageEnvKey].(string); ok {
		return strings.TrimSpace(image)
	}
	return ""
}

func applyVllmUpgradeSettings(service, previous map[string]interface{}, version string, params map[string]interface{}) error {
	service["image"] = "${IMAGE}"
	if vllm.IsGB10Version(version) {
		service["image"] = "${DSPARK_VLLM_IMAGE}"
	}
	if vllm.ShmMode(previous["ipc"]) == "editable" && vllm.ShmMode(service["ipc"]) == "editable" {
		if size := previous["shm_size"]; size != nil {
			service["shm_size"] = size
		} else {
			delete(service, "shm_size")
		}
	}
	imageType := resolveVllmVersionFamily(version, "")
	var gpu *dto.ModelGPUConfig
	if saved, ok := params["PANEL_VLLM_GPU_CONFIG"].(string); ok {
		if err := json.Unmarshal([]byte(saved), &gpu); err != nil {
			return err
		}
	} else if !vllm.IsGB10Version(version) {
		gpu = ReadModelGPU(previous, params, imageType)
	}
	overrides, err := vllm.SavedEnvironment(params)
	if err != nil {
		return err
	}
	values, err := vllm.ParseEnvironment(overrides)
	if err != nil {
		return err
	}
	_, savedKey := params["VLLM_API_KEY"]
	if len(values) > 0 || savedKey {
		environment, err := vllm.ComposeEnvironment(service["environment"])
		if err != nil {
			return err
		}
		vllm.ApplyEnvironmentOverrides(environment, values)
		if savedKey {
			environment["VLLM_API_KEY"] = "${VLLM_API_KEY:-}"
		}
		service["environment"] = environment
	}
	return ApplyModelGPU(service, gpu, params, imageType)
}
