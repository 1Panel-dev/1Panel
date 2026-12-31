package provider

import "testing"

func TestGMICloudProvider(t *testing.T) {
	meta, ok := Get("gmi")
	if !ok {
		t.Fatal("gmi provider is not in the catalog")
	}
	if meta.DisplayName != "GMI Cloud" || EnvKey("gmi") != "GMI_API_KEY" {
		t.Fatalf("display name %q, env key %q", meta.DisplayName, EnvKey("gmi"))
	}
	baseURL, err := ResolveBaseURL("gmi", "openai-completions", "")
	if err != nil {
		t.Fatal(err)
	}
	if baseURL != "https://api.gmi-serving.com/v1" {
		t.Fatalf("base url = %q", baseURL)
	}
	request := BuildVerifyRequest("gmi", "openai-completions", "", baseURL, "key", "deepseek-ai/DeepSeek-V4.1-Flash")
	if request.URL != "https://api.gmi-serving.com/v1/chat/completions" || request.Headers["Authorization"] != "Bearer key" {
		t.Fatalf("verify request = %s %q", request.URL, request.Headers["Authorization"])
	}
	patch, err := BuildOpenClawProviderPatch("gmi", "deepseek-ai/DeepSeek-V4.1-Flash", "openai-completions", "", baseURL, "key")
	if err != nil {
		t.Fatal(err)
	}
	if patch.PrimaryModel != "gmi/deepseek-ai/DeepSeek-V4.1-Flash" || patch.ModelID != "deepseek-ai/DeepSeek-V4.1-Flash" {
		t.Fatalf("primary model %q, model id %q", patch.PrimaryModel, patch.ModelID)
	}
}
