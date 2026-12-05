package service

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
)

func TestOpenclawMiniMaxM4Metadata(t *testing.T) {
	for _, api := range []string{"anthropic-messages", "openai-completions", "openai-responses"} {
		t.Run(api, func(t *testing.T) {
			account := &model.AgentAccount{Provider: "minimax", APIType: api}
			primary, entry, key, cfg, err := buildOpenclawAccountModelConfig(account, dto.AgentAccountModel{ID: "minimax/MiniMax-M4"})
			if err != nil {
				t.Fatal(err)
			}
			if primary != "minimax/MiniMax-M4" || key != "minimax" || cfg.Api != api {
				t.Fatalf("unexpected route: %s, %s, %s", primary, key, cfg.Api)
			}
			if !slices.Equal(entry.Input, []string{"text", "image"}) || entry.ContextWindow != 1000000 || entry.MaxTokens != 262144 {
				t.Fatalf("unexpected model capabilities: %+v", entry)
			}
			if api == "anthropic-messages" {
				if entry.Compat != nil {
					t.Fatalf("unexpected OpenAI compatibility on Messages: %+v", entry.Compat)
				}
			} else if !reflect.DeepEqual(entry.Compat["supportedReasoningEfforts"], []string{"low", "medium", "high", "xhigh", "max"}) {
				t.Fatalf("unexpected effort levels: %+v", entry.Compat)
			}
			if entry.Reasoning == nil || !*entry.Reasoning {
				t.Fatal("M4 must be advertised as a reasoning model")
			}
		})
	}
}

func TestOpenclawMiniMaxM4PreservesUserMetadata(t *testing.T) {
	account := &model.AgentAccount{Provider: "minimax", APIType: "openai-completions"}
	_, entry, key, cfg, err := buildOpenclawAccountModelConfig(account, dto.AgentAccountModel{ID: "MiniMax-M4"})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Models = []modelEntry{entry}
	next := &modelsConfig{Providers: map[string]modelProvider{key: cfg}}
	var conf map[string]interface{}
	const saved = `{"models":{"providers":{"minimax":{"models":[{
		"id": "MiniMax-M4", "contextWindow": 65536, "maxTokens": 8192,
		"input": ["text"], "reasoning": false, "compat": {"supportsDeveloperRole": false}
	}]}}}}`
	if err := json.Unmarshal([]byte(saved), &conf); err != nil {
		t.Fatal(err)
	}
	preserveOpenclawModelMetadata(conf, next)
	got := next.Providers[key].Models[0]
	if !slices.Equal(got.Input, []string{"text"}) || got.ContextWindow != 65536 || got.MaxTokens != 8192 {
		t.Fatalf("lost user metadata: %+v", got)
	}
	if got.Reasoning == nil || *got.Reasoning || !reflect.DeepEqual(got.Compat, map[string]interface{}{"supportsDeveloperRole": false}) {
		t.Fatalf("lost user reasoning or compatibility override: %+v", got)
	}
}

func TestOpenclawMiniMaxM4MetadataIsProviderScoped(t *testing.T) {
	account := &model.AgentAccount{Provider: "custom", APIType: "openai-completions"}
	_, entry, _, _, err := buildOpenclawAccountModelConfig(account, dto.AgentAccountModel{ID: "MiniMax-M4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(entry.Input) != 0 || entry.Reasoning != nil || entry.Compat != nil || entry.ContextWindow != 0 || entry.MaxTokens != 0 {
		t.Fatalf("unexpected capabilities on custom endpoint: %+v", entry)
	}
}
