package provider

import "testing"

func TestAIAPINetworkProvider(t *testing.T) {
	const key = "aiapi-network"
	meta, ok := Get(key)
	if !ok {
		t.Fatalf("%s is not in the catalog", key)
	}
	if meta.DisplayName != "AI API (aiapi.network)" || EnvKey(key) != "AIAPI_NETWORK_API_KEY" {
		t.Fatalf("display name %q, env key %q", meta.DisplayName, EnvKey(key))
	}
	baseURL, err := ResolveBaseURL(key, "openai-completions", "https://other.example/v1")
	if err != nil {
		t.Fatal(err)
	}
	if baseURL != "https://api.aiapi.network/v1" {
		t.Fatalf("base url = %q", baseURL)
	}
	request := BuildVerifyRequest(key, "openai-completions", "", baseURL, "test-key", "glm-5.3-flash")
	if request.URL != "https://api.aiapi.network/v1/chat/completions" || request.Headers["Authorization"] != "Bearer test-key" {
		t.Fatalf("verify request = %s %q", request.URL, request.Headers["Authorization"])
	}
	patch, err := BuildOpenClawProviderPatch(key, "glm-5.3-flash", "openai-completions", "", baseURL, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	if patch.PrimaryModel != "aiapi-network/glm-5.3-flash" || patch.ModelID != "glm-5.3-flash" || patch.BaseURL != baseURL {
		t.Fatalf("primary model %q, model id %q, base url %q", patch.PrimaryModel, patch.ModelID, patch.BaseURL)
	}
}
