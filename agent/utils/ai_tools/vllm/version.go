package vllm

import "strings"

const (
	gb10VersionPrefix   = "nvidia-"
	glm53VersionSuffix  = "-optimized-for-4-gb10-glm-5.3-flash-nvfp4"
	qwen38VersionSuffix = "-optimized-for-2-gb10-qwen3.8-flash-next-nvfp4"
	rtxVersionSuffix    = "-optimized-for-ds-v4.1-flash"
)

func IsRTXVersion(version string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(version)), rtxVersionSuffix)
}

func IsGB10Version(version string) bool {
	return GB10NodeCount(version) > 0
}

func IsQwen38GB10Version(version string) bool {
	return IsGB10Version(version) && strings.HasSuffix(strings.ToLower(strings.TrimSpace(version)), qwen38VersionSuffix)
}

func IsGLM53GB10Version(version string) bool {
	return IsGB10Version(version) && strings.HasSuffix(strings.ToLower(strings.TrimSpace(version)), glm53VersionSuffix)
}

func GB10NodeCount(version string) int {
	normalized := strings.ToLower(strings.TrimSpace(version))
	tag := strings.TrimPrefix(normalized, gb10VersionPrefix)
	if tag == normalized {
		return 0
	}
	for suffix, nodes := range map[string]int{
		"-optimized-for-2-gb10-ds-v4-flash":   2,
		glm53VersionSuffix:                    4,
		qwen38VersionSuffix:                   2,
		"-optimized-for-4-gb10-ds-v4.1-flash": 4,
	} {
		if strings.HasSuffix(tag, suffix) && strings.TrimSpace(strings.TrimSuffix(tag, suffix)) != "" {
			return nodes
		}
	}
	return 0
}
