package vllm

import (
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/utils/re"
)

const EnvironmentKey = "PANEL_VLLM_ENVIRONMENT_BASE64"

func ShmMode(ipc interface{}) string {
	switch ipc {
	case nil, "", "private", "shareable":
		return "editable"
	case "host":
		return "host"
	default:
		return "unavailable"
	}
}

func ParseEnvironment(content string) (map[string]string, error) {
	values := make(map[string]string)
	for index, line := range strings.Split(content, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !found || !re.VLLMEnvironmentKeyRegex.MatchString(key) || strings.ContainsRune(value, '\x00') {
			return nil, fmt.Errorf("invalid environment variable on line %d: expected KEY=value", index+1)
		}
		values[key] = value
	}
	return values, nil
}

func ComposeEnvironment(raw interface{}) (map[string]interface{}, error) {
	switch value := raw.(type) {
	case nil:
		return make(map[string]interface{}), nil
	case map[string]interface{}:
		return value, nil
	case []interface{}:
		values := make(map[string]interface{})
		for _, entry := range value {
			line, ok := entry.(string)
			if !ok {
				return nil, fmt.Errorf("invalid Compose environment")
			}
			key, value, found := strings.Cut(line, "=")
			if found {
				values[key] = value
			} else {
				values[key] = nil
			}
		}
		return values, nil
	default:
		return nil, fmt.Errorf("invalid Compose environment")
	}
}

func SavedEnvironment(params map[string]interface{}) (string, error) {
	encoded, _ := params[EnvironmentKey].(string)
	value, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("invalid saved vLLM environment: %w", err)
	}
	return string(value), nil
}

func ApplyEnvironmentOverrides(environment map[string]interface{}, values map[string]string) {
	for key, value := range values {
		environment[key] = strings.ReplaceAll(value, "$", "$$")
	}
}
