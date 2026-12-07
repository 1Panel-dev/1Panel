package service

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/re"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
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
	wantCompat := map[string]interface{}{
		"supportsDeveloperRole":     false,
		"supportedReasoningEfforts": []string{"low", "medium", "high", "xhigh", "max"},
	}
	if got.Reasoning == nil || *got.Reasoning || !reflect.DeepEqual(got.Compat, wantCompat) {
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

func TestOpenclawMiniMaxM4UpgradesSavedModel(t *testing.T) {
	account := &model.AgentAccount{Provider: "minimax", APIType: "openai-completions"}
	_, entry, key, cfg, err := buildOpenclawAccountModelConfig(account, dto.AgentAccountModel{ID: "MiniMax-M4"})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Models = []modelEntry{entry}
	next := &modelsConfig{Providers: map[string]modelProvider{key: cfg}}
	var conf map[string]interface{}
	const saved = `{"models":{"providers":{"minimax":{"models":[{"id":"MiniMax-M4","name":"MiniMax-M4","compat":{"supportedReasoningEfforts":["high"]}}]}}}}`
	if err := json.Unmarshal([]byte(saved), &conf); err != nil {
		t.Fatal(err)
	}
	preserveOpenclawModelMetadata(conf, next)
	got := next.Providers[key].Models[0]
	if !slices.Equal(got.Input, []string{"text", "image"}) || got.ContextWindow != 1000000 || got.MaxTokens != 262144 {
		t.Fatalf("missing M4 defaults: %+v", got)
	}
	if !reflect.DeepEqual(got.Compat["supportedReasoningEfforts"], []interface{}{"high"}) {
		t.Fatalf("lost explicit effort levels: %+v", got.Compat)
	}
}

func TestOpenclawMiniMaxM4ResetsTokenLimits(t *testing.T) {
	re.Init()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "accounts.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	oldDB := global.DB
	global.DB = db
	t.Cleanup(func() {
		global.DB = oldDB
		_ = sqlDB.Close()
	})
	if err := db.AutoMigrate(&model.AgentAccountModel{}); err != nil {
		t.Fatal(err)
	}
	account := &model.AgentAccount{Provider: "minimax", APIType: "openai-completions"}
	account.ID = 1
	if err := db.Create(&model.AgentAccountModel{AccountID: account.ID, Model: "MiniMax-M4"}).Error; err != nil {
		t.Fatal(err)
	}
	_, _, models, err := buildOpenclawModelsFromAccount(account, "MiniMax-M4")
	if err != nil {
		t.Fatal(err)
	}
	conf := map[string]interface{}{}
	if err := applyOpenclawModelsConfig(conf, models); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ contextWindow, maxTokens, wantContext, wantMax int }{
		{65536, 8192, 65536, 8192},
		{0, 4096, 1000000, 4096},
		{32768, 0, 32768, 262144},
		{0, 0, 1000000, 262144},
	} {
		metadata := []dto.AgentModelMetadata{{Model: "MiniMax-M4", InputMode: "auto", ContextWindow: tc.contextWindow, MaxTokens: tc.maxTokens}}
		if err := applyOpenclawModelMetadata(conf, account, metadata); err != nil {
			t.Fatal(err)
		}
		got := readOpenclawModelsConfig(conf).Providers["minimax"].Models[0]
		if got.ContextWindow != tc.wantContext || got.MaxTokens != tc.wantMax {
			t.Fatalf("submitted limits (%d, %d): got (%d, %d), want (%d, %d)", tc.contextWindow, tc.maxTokens, got.ContextWindow, got.MaxTokens, tc.wantContext, tc.wantMax)
		}
	}
}
