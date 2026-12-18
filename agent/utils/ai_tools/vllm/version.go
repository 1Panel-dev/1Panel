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

func IsGB10RecipeVersion(version string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(version)), "nvidia-recipe-") && IsGB10Version(version)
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

func ResolveImage(image, imageType, tag string) string {
	image = strings.TrimSpace(image)
	tag = strings.TrimSpace(tag)
	if IsGB10RecipeVersion(imageType + "-" + tag) {
		tag = strings.TrimPrefix(tag, "recipe-")
	}
	defaultImage := ""
	switch imageType {
	case "intel":
		defaultImage = "intel/llm-scaler-vllm:" + tag
	case "ascend":
		if tag != "" && !strings.HasPrefix(strings.ToLower(tag), "v") {
			tag = "v" + tag
		}
		defaultImage = "quay.io/ascend/vllm-ascend:" + tag
	default:
		if tag != "" && tag != "qwen4" && !strings.HasPrefix(strings.ToLower(tag), "v") {
			tag = "v" + tag
		}
		defaultImage = "vllm/vllm-openai:" + tag
		versionTag, suffix, _ := strings.Cut(tag, "-")
		switch suffix {
		case strings.TrimPrefix(glm53VersionSuffix, "-"):
			defaultImage = "swr.cn-south-1.myhuaweicloud.com/vllm/vllm/vllm-openai:glm53-aarch"
		case strings.TrimPrefix(qwen38VersionSuffix, "-"):
			defaultImage = "vllm/vllm-openai:" + versionTag
		case "optimized-for-ds-v4-flash":
			defaultImage = "1panel/vllm-gb10-dual-node:" + strings.TrimPrefix(tag, "v")
		case "optimized-for-2-gb10-ds-v4-flash", "optimized-for-4-gb10-ds-v4.1-flash":
			defaultImage = "1panel/vllm:" + strings.TrimPrefix(tag, "v")
		case "optimized-for-ds-v4.1-flash":
			defaultImage = "1panel/vllm:" + tag
		}
		if defaultImage != "vllm/vllm-openai:"+tag && image == "vllm/vllm-openai:"+tag {
			image = ""
		}
	}
	if image == "" {
		return defaultImage
	}
	return image
}
