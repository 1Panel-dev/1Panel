package service

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"gopkg.in/yaml.v3"
)

func validRuntimeLimit(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && math.Round(v*100)/100 == v
}

func validateRuntimeLimits(l request.RuntimeResourceLimits, resource string) error {
	var cpu, memory float64
	if l.CpuQuota != nil {
		cpu = *l.CpuQuota
		if !validRuntimeLimit(cpu) || (cpu != 0 && cpu < 0.01) {
			return buserr.WithDetail("ErrInvalidParams", "cpuQuota", nil)
		}
	}
	var bytes float64
	if l.MemoryLimit != nil {
		memory = *l.MemoryLimit
		if l.MemoryUnit != "M" && l.MemoryUnit != "G" && (memory != 0 || l.MemoryUnit != "") {
			return buserr.WithDetail("ErrInvalidParams", "memoryUnit", nil)
		}
		bytes = memory * (1 << 20)
		if l.MemoryUnit == "G" {
			bytes *= 1024
		}
		if !validRuntimeLimit(memory) || (memory != 0 && bytes < 6<<20) || bytes >= 1<<63 {
			return buserr.WithDetail("ErrInvalidParams", "memoryLimit", nil)
		}
	}
	if cpu == 0 && memory == 0 {
		return nil
	}
	if resource == constant.ResourceLocal {
		return buserr.WithDetail("ErrInvalidParams", "runtime resource limits", nil)
	}
	host, err := new(ContainerService).LoadResourceLimit()
	if err != nil {
		return err
	}
	if cpu > float64(host.CPU) {
		return buserr.WithDetail("ErrInvalidParams", formatCPULimitExceeded(host.CPU), nil)
	}
	if bytes > float64(host.Memory) {
		return buserr.WithDetail("ErrInvalidParams", formatMemoryLimitExceeded(l.MemoryUnit, host.Memory), nil)
	}
	return nil
}

func formatCPULimitExceeded(hostCPU int) string {
	if hostCPU <= 0 {
		return "cpuQuota exceeds host limit (allowed: 0 cores)"
	}
	return fmt.Sprintf("cpuQuota exceeds host limit (allowed: 0.01-%d cores)", hostCPU)
}

func formatMemoryLimitExceeded(unit string, hostMemory uint64) string {
	minVal := 6.0
	divisor := float64(1 << 20)
	label := "MB"
	if unit == "G" {
		minVal = 0.01
		divisor = float64(1 << 30)
		label = "GB"
	}
	maxVal := math.Floor((float64(hostMemory)/divisor)*100) / 100
	if maxVal < minVal {
		return fmt.Sprintf("memoryLimit exceeds host limit (max: %s %s)", formatRuntimeLimit(maxVal), label)
	}
	return fmt.Sprintf("memoryLimit exceeds host limit (allowed: %s-%s %s)", formatRuntimeLimit(minVal), formatRuntimeLimit(maxVal), label)
}

var runtimeDecimal = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,2})?$`)

func defaultRuntimeLimits() request.RuntimeResourceLimits {
	return request.RuntimeResourceLimits{CpuQuota: new(float64), MemoryLimit: new(float64), MemoryUnit: "M"}
}

func parseRuntimeCPU(raw string) (*float64, error) {
	if raw == "" || raw == "0" {
		return new(float64), nil
	}
	if !runtimeDecimal.MatchString(raw) {
		return nil, fmt.Errorf("invalid %s", constant.CPUS)
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return nil, err
	}
	return &value, nil
}

func parseRuntimeMemory(raw string) (*float64, string, error) {
	if raw == "" || raw == "0" {
		return new(float64), "M", nil
	}
	unit := strings.ToUpper(raw[len(raw)-1:])
	if unit != "M" && unit != "G" {
		return nil, "", fmt.Errorf("invalid %s unit", constant.MemoryLimit)
	}
	num := raw[:len(raw)-1]
	if !runtimeDecimal.MatchString(num) {
		return nil, "", fmt.Errorf("invalid %s", constant.MemoryLimit)
	}
	value, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return nil, "", err
	}
	return &value, unit, nil
}

func runtimeLimitsForDisplay(name string, env map[string]string) request.RuntimeResourceLimits {
	limits := request.RuntimeResourceLimits{MemoryUnit: "M"}
	cpu, err := parseRuntimeCPU(env[constant.CPUS])
	if err != nil {
		global.LOG.Warnf("read runtime [%s] cpu limit: %v", name, err)
	} else {
		limits.CpuQuota = cpu
	}
	memory, unit, err := parseRuntimeMemory(env[constant.MemoryLimit])
	if err != nil {
		global.LOG.Warnf("read runtime [%s] memory limit: %v", name, err)
	} else {
		limits.MemoryLimit = memory
		limits.MemoryUnit = unit
	}
	return limits
}

func readRuntimeLimits(env map[string]string) (request.RuntimeResourceLimits, error) {
	limits := request.RuntimeResourceLimits{MemoryUnit: "M"}
	cpu, cpuErr := parseRuntimeCPU(env[constant.CPUS])
	if cpuErr == nil {
		limits.CpuQuota = cpu
	}
	memory, unit, memErr := parseRuntimeMemory(env[constant.MemoryLimit])
	if memErr == nil {
		limits.MemoryLimit = memory
		limits.MemoryUnit = unit
	}
	return limits, errors.Join(cpuErr, memErr)
}

func formatRuntimeLimit(value float64) string {
	if value == 0 {
		return "0"
	}
	return strconv.FormatFloat(math.Round(value*100)/100, 'f', -1, 64)
}

func runtimeTargetContainerName(env map[string]string, fallback string) string {
	if name := env["CONTAINER_NAME"]; name != "" {
		return name
	}
	return fallback
}

func isRuntimeComposeTarget(serviceCount int, serviceContainer, targetContainer string) bool {
	return serviceCount == 1 || serviceContainer == "${CONTAINER_NAME}" || (targetContainer != "" && serviceContainer == targetContainer)
}

func locateRuntimeComposeService(services map[string]any, containerName string) (map[string]any, error) {
	var target map[string]any
	for key, v := range services {
		s, ok := v.(map[string]any)
		if !ok || s == nil {
			return nil, fmt.Errorf("invalid compose service %s", key)
		}
		container, _ := s["container_name"].(string)
		if !isRuntimeComposeTarget(len(services), container, containerName) {
			continue
		}
		if target != nil {
			return nil, fmt.Errorf("ambiguous runtime compose service")
		}
		target = s
	}
	if target == nil {
		return nil, fmt.Errorf("runtime compose service not found")
	}
	return target, nil
}

func locateRuntimeComposeServiceNode(yml []byte, containerName string) (*yaml.Node, error) {
	var project struct {
		Services yaml.Node `yaml:"services"`
	}
	if err := yaml.Unmarshal(yml, &project); err != nil {
		return nil, err
	}
	services := &project.Services
	if services.Kind == yaml.AliasNode {
		services = services.Alias
	}
	if services.Kind == 0 {
		return nil, nil
	}
	if services.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("unsupported services format")
	}
	serviceCount := len(services.Content) / 2
	if serviceCount == 0 {
		return nil, nil
	}
	var target *yaml.Node
	for i := 0; i < len(services.Content); i += 2 {
		key := services.Content[i].Value
		node := services.Content[i+1]
		if node.Kind == yaml.AliasNode {
			node = node.Alias
		}
		if node == nil || node.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("invalid compose service %s", key)
		}
		var meta struct {
			ContainerName string `yaml:"container_name"`
		}
		if err := node.Decode(&meta); err != nil {
			return nil, err
		}
		if !isRuntimeComposeTarget(serviceCount, meta.ContainerName, containerName) {
			continue
		}
		if target != nil {
			return nil, fmt.Errorf("ambiguous runtime compose service")
		}
		target = node
	}
	if target == nil {
		return nil, fmt.Errorf("runtime compose service not found")
	}
	return target, nil
}

func runtimeComposeService(services map[string]any, env map[string]string, create request.RuntimeCreate) (map[string]any, error) {
	paramContainer, _ := create.Params["CONTAINER_NAME"].(string)
	target, err := locateRuntimeComposeService(services, runtimeTargetContainerName(env, paramContainer))
	if err != nil {
		return nil, err
	}
	// A zero from an unconfigured form must not take ownership of manual Compose limits.
	if create.CpuQuota != nil && (*create.CpuQuota != 0 || env[constant.CPUS] != "") {
		env[constant.CPUS] = formatRuntimeLimit(*create.CpuQuota)
	}
	if create.MemoryLimit != nil && (*create.MemoryLimit != 0 || env[constant.MemoryLimit] != "") {
		env[constant.MemoryLimit] = "0"
		if *create.MemoryLimit != 0 {
			env[constant.MemoryLimit] = formatRuntimeLimit(*create.MemoryLimit) + create.MemoryUnit
		}
	}
	if env[constant.CPUS] == "" && env[constant.MemoryLimit] == "" {
		return target, nil
	}
	limits := target
	for _, key := range []string{"deploy", "resources", "limits"} {
		if _, ok := limits[key]; !ok {
			limits[key] = map[string]any{}
		}
		next, ok := limits[key].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("invalid compose %s", key)
		}
		limits = next
	}
	for _, item := range []struct{ key, top, variable string }{
		{"cpus", "cpus", constant.CPUS},
		{"memory", "mem_limit", constant.MemoryLimit},
	} {
		if env[item.variable] == "" {
			continue
		}
		if _, ok := target[item.top]; ok {
			return nil, fmt.Errorf("conflicting compose %s", item.top)
		}
		ref := "${" + item.variable + "}"
		if old, ok := limits[item.key]; ok && old != ref {
			return nil, fmt.Errorf("conflicting compose limits.%s", item.key)
		}
		limits[item.key] = ref
	}
	return target, nil
}
