package service

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
)

func validRuntimeLimit(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && math.Round(v*100)/100 == v
}

func validateRuntimeLimits(l request.RuntimeResourceLimits, resource string) error {
	var cpu, memory float64
	if l.CpuQuota != nil {
		cpu = *l.CpuQuota
	}
	if l.MemoryLimit != nil {
		memory = *l.MemoryLimit
	}
	if !validRuntimeLimit(cpu) || cpu != 0 && cpu < 0.01 {
		return buserr.WithDetail("ErrInvalidParams", "cpuQuota", nil)
	}
	if l.MemoryUnit != "M" && l.MemoryUnit != "G" && (memory != 0 || l.MemoryUnit != "") {
		return buserr.WithDetail("ErrInvalidParams", "memoryUnit", nil)
	}
	if cpu == 0 && memory == 0 {
		return nil
	}
	if resource == constant.ResourceLocal {
		return buserr.WithDetail("ErrInvalidParams", "runtime resource limits", nil)
	}
	bytes := memory * (1 << 20)
	if l.MemoryUnit == "G" {
		bytes *= 1024
	}
	if !validRuntimeLimit(memory) || memory != 0 && bytes < 6<<20 || bytes >= 1<<63 {
		return buserr.WithDetail("ErrInvalidParams", "memoryLimit", nil)
	}
	host, err := new(ContainerService).LoadResourceLimit()
	if err != nil {
		return err
	}
	if cpu > float64(host.CPU) || bytes > float64(host.Memory) {
		return buserr.WithDetail("ErrInvalidParams", "runtime resource limits", nil)
	}
	return nil
}

var runtimeDecimal = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,2})?$`)

func defaultRuntimeLimits() request.RuntimeResourceLimits {
	return request.RuntimeResourceLimits{CpuQuota: new(float64), MemoryLimit: new(float64), MemoryUnit: "M"}
}

func runtimeLimitsForDisplay(name string, env map[string]string) request.RuntimeResourceLimits {
	limits, err := readRuntimeLimits(env)
	if err != nil {
		global.LOG.Warnf("read runtime [%s] limits: %v", name, err)
		return defaultRuntimeLimits()
	}
	return limits
}

func readRuntimeLimits(env map[string]string) (request.RuntimeResourceLimits, error) {
	l := defaultRuntimeLimits()
	for _, field := range []struct {
		key    string
		target *float64
	}{{constant.CPUS, l.CpuQuota}, {constant.MemoryLimit, l.MemoryLimit}} {
		key := field.key
		raw := env[key]
		if raw == "" || raw == "0" {
			continue
		}
		if key == constant.MemoryLimit {
			l.MemoryUnit = strings.ToUpper(raw[len(raw)-1:])
			raw = raw[:len(raw)-1]
			if l.MemoryUnit != "M" && l.MemoryUnit != "G" {
				return l, fmt.Errorf("invalid %s unit", key)
			}
		}
		if !runtimeDecimal.MatchString(raw) {
			return l, fmt.Errorf("invalid %s", key)
		}
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return l, err
		}
		*field.target = value
	}
	return l, nil
}

func formatRuntimeLimit(value float64) string {
	if value == 0 {
		return "0"
	}
	return strconv.FormatFloat(math.Round(value*100)/100, 'f', -1, 64)
}

func runtimeComposeService(services map[string]any, env map[string]string, create request.RuntimeCreate) (map[string]any, error) {
	var target map[string]any
	name := env["CONTAINER_NAME"]
	if name == "" {
		name, _ = create.Params["CONTAINER_NAME"].(string)
	}
	for key, v := range services {
		s, ok := v.(map[string]any)
		if !ok || s == nil {
			return nil, fmt.Errorf("invalid compose service %s", key)
		}
		container, _ := s["container_name"].(string)
		if len(services) > 1 && container != "${CONTAINER_NAME}" && (name == "" || container != name) {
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
