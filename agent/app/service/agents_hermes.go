package service

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	providercatalog "github.com/1Panel-dev/1Panel/agent/app/provider"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
)

const hermesWorkspaceDir = "/opt/data/workspace"
const hermesExecutablePath = "/opt/hermes/.venv/bin/hermes"

type hermesConfig struct {
	Model    hermesModelConfig    `yaml:"model"`
	Terminal hermesTerminalConfig `yaml:"terminal"`
	Timezone string               `yaml:"timezone,omitempty"`
}

type hermesModelConfig struct {
	Default  string `yaml:"default"`
	Provider string `yaml:"provider"`
	BaseURL  string `yaml:"base_url,omitempty"`
	APIKey   string `yaml:"api_key,omitempty"`
}

type hermesTerminalConfig struct {
	Backend string `yaml:"backend"`
	Cwd     string `yaml:"cwd"`
}

type hermesEnvEntry struct {
	Key   string
	Value string
}

func buildHermesDockerExecCommandArgs(containerName, command string, commandArgs ...string) []string {
	args := []string{"exec", "-u", "hermes", containerName, command}
	return append(args, commandArgs...)
}

func buildHermesDockerExecArgs(containerName string, hermesArgs ...string) []string {
	return buildHermesDockerExecCommandArgs(containerName, "hermes", hermesArgs...)
}

func writeInstalledHermesModelConfig(agent *model.Agent, account *model.AgentAccount, modelName string) error {
	cfg, err := readHermesConfig(agent.ConfigPath)
	if err != nil {
		return err
	}
	var version string
	if account.Provider == "custom" {
		install, err := appInstallRepo.GetFirst(repo.WithByID(agent.AppInstallID))
		if err != nil {
			return err
		}
		version = install.Version
	}
	return writeHermesConfig(path.Dir(agent.ConfigPath), version, account, modelName, cfg.Timezone)
}

func writeHermesConfig(confDir, version string, account *model.AgentAccount, modelName, timezone string) error {
	if strings.TrimSpace(confDir) == "" {
		return fmt.Errorf("config dir is required")
	}
	if account == nil {
		return fmt.Errorf("account is required")
	}
	if strings.TrimSpace(modelName) == "" {
		return fmt.Errorf("model is required")
	}
	fileOp := files.NewFileOp()
	if !fileOp.Stat(confDir) {
		if err := fileOp.CreateDir(confDir, constant.DirPerm); err != nil {
			return err
		}
	}

	provider := resolveHermesProvider(account.Provider, account.APIType)
	configPath := path.Join(confDir, "config.yaml")
	cfg, err := readHermesConfigMap(configPath)
	if err != nil {
		return err
	}
	model := map[string]interface{}{
		"default":  resolveHermesModel(account.Provider, provider, modelName),
		"provider": provider,
		"base_url": account.BaseURL,
	}
	if provider == "custom" && account.APIKey != "" {
		model["api_key"] = "${CUSTOM_API_KEY}"
	}
	if err := configureHermesCustomProvider(cfg, model, account, version); err != nil {
		return err
	}
	cfg["model"] = model
	cfg["terminal"] = map[string]interface{}{
		"backend": "local",
		"cwd":     hermesWorkspaceDir,
	}
	if timezone != "" {
		cfg["timezone"] = timezone
	} else {
		delete(cfg, "timezone")
	}
	if err := writeHermesConfigMap(configPath, cfg); err != nil {
		return err
	}
	return writeHermesModelEnv(path.Join(confDir, ".env"), account)
}

func configureHermesCustomProvider(cfg, modelConfig map[string]interface{}, account *model.AgentAccount, version string) error {
	providers, _ := cfg["providers"].(map[string]interface{})
	for key, value := range providers {
		entry, _ := value.(map[string]interface{})
		if strings.HasPrefix(key, "1panel") && entry["managed_by"] == "1panel" {
			delete(providers, key)
			if len(providers) == 0 {
				delete(cfg, "providers")
			}
		}
	}
	if account.Provider != "custom" {
		return nil
	}
	var transport string
	switch account.APIType {
	case "openai-responses":
		transport = "codex_responses"
	case "openai-completions":
		transport = "chat_completions"
	case "anthropic-messages":
		transport = "anthropic_messages"
	default:
		return nil
	}
	if v, ok := hermesComparableVersion(version); !ok || common.CompareVersion("0.12.0", v) {
		modelConfig["api_mode"] = transport
		return nil
	}
	if providers == nil {
		if cfg["providers"] != nil {
			return fmt.Errorf("invalid Hermes providers configuration: expected a mapping")
		}
		providers = make(map[string]interface{})
	}
	name := hermesCustomProviderName(providers, cfg["custom_providers"])
	entry := map[string]interface{}{
		"managed_by": "1panel",
		"base_url":   account.BaseURL,
		"transport":  transport,
	}
	if account.APIKey != "" {
		entry["key_env"] = "CUSTOM_API_KEY"
	}
	providers[name] = entry
	cfg["providers"] = providers
	modelConfig["provider"] = "custom:" + name
	delete(modelConfig, "base_url")
	delete(modelConfig, "api_key")
	return nil
}

func hermesCustomProviderName(providers map[string]interface{}, legacy interface{}) string {
	used := make(map[string]bool)
	reserve := func(value interface{}) {
		name, _ := value.(string)
		name = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), " ", "-")
		used[strings.TrimPrefix(name, "custom:")] = true
	}
	for key, value := range providers {
		entry, _ := value.(map[string]interface{})
		reserve(key)
		reserve(entry["name"])
	}
	entries, _ := legacy.([]interface{})
	for _, value := range entries {
		entry, _ := value.(map[string]interface{})
		reserve(entry["name"])
		reserve(entry["provider_key"])
	}
	name := "1panel"
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("1panel-%d", i)
	}
	return name
}

func prepareHermesInstallFiles(appInstall *model.AppInstall, account *model.AgentAccount, modelName string) error {
	if appInstall == nil {
		return fmt.Errorf("app install is required")
	}
	dataDir := path.Join(appInstall.GetPath(), "data")
	if err := writeHermesConfig(dataDir, appInstall.Version, account, modelName, normalizeHermesTimezone(common.LoadTimeZoneByCmd())); err != nil {
		return err
	}
	return files.NewFileOp().ChownR(dataDir, "1000", "1000", true)
}

func readHermesConfig(configPath string) (*hermesConfig, error) {
	content, err := files.NewFileOp().GetContent(configPath)
	if err != nil {
		return nil, err
	}
	var cfg hermesConfig
	if err := yaml.Unmarshal(content, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func readHermesConfigMap(configPath string) (map[string]interface{}, error) {
	fileOp := files.NewFileOp()
	if !fileOp.Stat(configPath) {
		return map[string]interface{}{}, nil
	}
	content, err := fileOp.GetContent(configPath)
	if err != nil {
		return nil, err
	}
	cfg := map[string]interface{}{}
	if strings.TrimSpace(string(content)) == "" {
		return cfg, nil
	}
	if err := yaml.Unmarshal(content, &cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func writeHermesConfigMap(configPath string, cfg map[string]interface{}) error {
	payload, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return files.NewFileOp().SaveFile(configPath, string(payload), 0600)
}

func readHermesTelegramChannelConfig(confDir string) (*dto.AgentTelegramConfig, error) {
	envMap, err := readAgentEnvMap(path.Join(confDir, ".env"))
	if err != nil {
		return nil, err
	}
	cfg, err := readHermesConfigMap(path.Join(confDir, "config.yaml"))
	if err != nil {
		return nil, err
	}

	allowFrom := splitHermesEnvList(envMap["TELEGRAM_ALLOWED_USERS"])
	requireMention := extractBoolValue(childMap(cfg, "telegram")["require_mention"], false)
	dmPolicy := ""
	if extractHermesEnvBool(envMap, "TELEGRAM_ALLOW_ALL_USERS", false) {
		dmPolicy = "open"
	} else if len(allowFrom) > 0 {
		dmPolicy = "allowlist"
	} else if envMap["TELEGRAM_BOT_TOKEN"] != "" {
		dmPolicy = "pairing"
	}
	groupPolicy := ""
	if requireMention {
		groupPolicy = "allowlist"
	} else if envMap["TELEGRAM_BOT_TOKEN"] != "" {
		groupPolicy = "open"
	}
	token := envMap["TELEGRAM_BOT_TOKEN"]
	result := &dto.AgentTelegramConfig{
		Enabled:        token != "",
		DmPolicy:       dmPolicy,
		AllowFrom:      allowFrom,
		RequireMention: requireMention,
		GroupPolicy:    groupPolicy,
		GroupAllowFrom: []string{},
		Streaming:      "",
		DefaultAccount: "",
	}
	if token != "" {
		result.Bots = []dto.AgentTelegramBot{
			{
				AgentChannelBotBase: dto.AgentChannelBotBase{
					AccountID: "default",
					Name:      "Default",
					Enabled:   true,
					IsDefault: true,
				},
				BotToken:    token,
				DmPolicy:    dmPolicy,
				GroupPolicy: groupPolicy,
				Streaming:   "",
			},
		}
	}
	return result, nil
}

func writeHermesTelegramChannelConfig(confDir string, config dto.AgentTelegramConfig) error {
	envPath := path.Join(confDir, ".env")
	envMap, err := readAgentEnvMap(envPath)
	if err != nil {
		return err
	}
	token := firstHermesTelegramBotToken(config.Bots, config.DefaultAccount)
	if token != "" {
		envMap["TELEGRAM_BOT_TOKEN"] = token
	} else {
		delete(envMap, "TELEGRAM_BOT_TOKEN")
	}
	delete(envMap, "TELEGRAM_ALLOWED_USERS")
	delete(envMap, "TELEGRAM_ALLOW_ALL_USERS")
	switch config.DmPolicy {
	case "open":
		envMap["TELEGRAM_ALLOW_ALL_USERS"] = "true"
	case "allowlist":
		if allow := joinHermesEnvList(config.AllowFrom); allow != "" {
			envMap["TELEGRAM_ALLOWED_USERS"] = allow
		}
	}
	if err := writeAgentEnvMap(envPath, envMap, []string{
		"TELEGRAM_BOT_TOKEN",
		"TELEGRAM_ALLOWED_USERS",
		"TELEGRAM_ALLOW_ALL_USERS",
	}); err != nil {
		return err
	}

	configPath := path.Join(confDir, "config.yaml")
	cfg, err := readHermesConfigMap(configPath)
	if err != nil {
		return err
	}
	telegram := ensureChildMap(cfg, "telegram")
	telegram["require_mention"] = config.RequireMention
	return writeHermesConfigMap(configPath, cfg)
}

func readHermesDiscordChannelConfig(confDir string) (*dto.AgentDiscordConfig, error) {
	envMap, err := readAgentEnvMap(path.Join(confDir, ".env"))
	if err != nil {
		return nil, err
	}
	cfg, err := readHermesConfigMap(path.Join(confDir, "config.yaml"))
	if err != nil {
		return nil, err
	}

	allowFrom := splitHermesEnvList(envMap["DISCORD_ALLOWED_USERS"])
	requireMention := extractBoolValue(childMap(cfg, "discord")["require_mention"], false)
	dmPolicy := ""
	if extractHermesEnvBool(envMap, "DISCORD_ALLOW_ALL_USERS", false) {
		dmPolicy = "open"
	} else if len(allowFrom) > 0 {
		dmPolicy = "allowlist"
	} else if envMap["DISCORD_BOT_TOKEN"] != "" {
		dmPolicy = "pairing"
	}
	groupPolicy := ""
	if requireMention {
		groupPolicy = "allowlist"
	} else if envMap["DISCORD_BOT_TOKEN"] != "" {
		groupPolicy = "open"
	}
	token := envMap["DISCORD_BOT_TOKEN"]
	result := &dto.AgentDiscordConfig{
		Enabled:        token != "",
		DmPolicy:       dmPolicy,
		AllowFrom:      allowFrom,
		RequireMention: requireMention,
		GroupPolicy:    groupPolicy,
		DefaultAccount: "",
	}
	if token != "" {
		result.Bots = []dto.AgentDiscordBot{
			{
				AgentChannelBotBase: dto.AgentChannelBotBase{
					AccountID: "default",
					Name:      "Default",
					Enabled:   true,
					IsDefault: true,
				},
				Token: token,
			},
		}
	}
	return result, nil
}

func writeHermesDiscordChannelConfig(confDir string, config dto.AgentDiscordConfig) error {
	envPath := path.Join(confDir, ".env")
	envMap, err := readAgentEnvMap(envPath)
	if err != nil {
		return err
	}
	token := firstHermesDiscordBotToken(config.Bots, config.DefaultAccount)
	if token != "" {
		envMap["DISCORD_BOT_TOKEN"] = token
	} else {
		delete(envMap, "DISCORD_BOT_TOKEN")
	}
	delete(envMap, "DISCORD_ALLOWED_USERS")
	delete(envMap, "DISCORD_ALLOW_ALL_USERS")
	switch config.DmPolicy {
	case "open":
		envMap["DISCORD_ALLOW_ALL_USERS"] = "true"
	case "allowlist":
		if allow := joinHermesEnvList(config.AllowFrom); allow != "" {
			envMap["DISCORD_ALLOWED_USERS"] = allow
		}
	}
	if err := writeAgentEnvMap(envPath, envMap, []string{
		"DISCORD_BOT_TOKEN",
		"DISCORD_ALLOWED_USERS",
		"DISCORD_ALLOW_ALL_USERS",
	}); err != nil {
		return err
	}

	configPath := path.Join(confDir, "config.yaml")
	cfg, err := readHermesConfigMap(configPath)
	if err != nil {
		return err
	}
	discord := ensureChildMap(cfg, "discord")
	discord["require_mention"] = config.RequireMention
	return writeHermesConfigMap(configPath, cfg)
}

func deleteHermesEnvKeys(confDir string, keys ...string) error {
	envPath := path.Join(confDir, ".env")
	envMap, err := readAgentEnvMap(envPath)
	if err != nil {
		return err
	}
	for _, key := range keys {
		delete(envMap, key)
	}
	return writeAgentEnvMap(envPath, envMap, keys)
}

func deleteHermesConfigSections(confDir string, topLevelKeys []string, platformKeys []string) error {
	configPath := path.Join(confDir, "config.yaml")
	cfg, err := readHermesConfigMap(configPath)
	if err != nil {
		return err
	}
	for _, key := range topLevelKeys {
		delete(cfg, key)
	}
	if len(platformKeys) > 0 {
		if platforms, ok := cfg["platforms"].(map[string]interface{}); ok {
			for _, key := range platformKeys {
				delete(platforms, key)
			}
			if len(platforms) == 0 {
				delete(cfg, "platforms")
			}
		}
	}
	return writeHermesConfigMap(configPath, cfg)
}

func deleteHermesTelegramChannelConfig(confDir string) error {
	if err := deleteHermesEnvKeys(confDir,
		"TELEGRAM_BOT_TOKEN",
		"TELEGRAM_ALLOWED_USERS",
		"TELEGRAM_ALLOW_ALL_USERS",
		"TELEGRAM_HOME_CHANNEL",
	); err != nil {
		return err
	}
	return deleteHermesConfigSections(confDir, []string{"telegram"}, []string{"telegram"})
}

func deleteHermesDiscordChannelConfig(confDir string) error {
	if err := deleteHermesEnvKeys(confDir,
		"DISCORD_BOT_TOKEN",
		"DISCORD_ALLOWED_USERS",
		"DISCORD_ALLOW_ALL_USERS",
		"DISCORD_HOME_CHANNEL",
	); err != nil {
		return err
	}
	return deleteHermesConfigSections(confDir, []string{"discord"}, []string{"discord"})
}

func normalizeHermesTimezone(timezone string) string {
	timezone = strings.TrimSpace(timezone)
	if timezone == "" {
		return ""
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return ""
	}
	return timezone
}

func resolveHermesProvider(provider, apiType string) string {
	if apiType == "anthropic-messages" && (provider == "deepseek" || provider == "bailian" || provider == "bailian-coding-plan" || provider == "ark" || provider == "ark-coding-plan" || provider == "xiaomi") {
		return "anthropic"
	}
	switch provider {
	case "":
		return "custom"
	case "moonshot":
		return "kimi-coding"
	case "kimi":
		return "kimi-coding-cn"
	case "openrouter", "anthropic", "deepseek", "gemini", "zai", "kimi-coding", "xiaomi":
		return provider
	case "minimax":
		return "minimax-cn"
	default:
		return "custom"
	}
}

func resolveHermesModel(sourceProvider, targetProvider, modelName string) string {
	target := strings.TrimSpace(modelName)
	if target == "" {
		return ""
	}
	if targetProvider != "custom" {
		return target
	}
	return providercatalog.NormalizeModelID(sourceProvider, target)
}

type hermesYAMLString string

func (s *hermesYAMLString) UnmarshalYAML(node *yaml.Node) error {
	if node.ShortTag() != "!!str" {
		return fmt.Errorf("invalid Hermes configuration at line %d: expected a string", node.Line)
	}
	*s = hermesYAMLString(node.Value)
	return nil
}

type hermesProviderEntry struct {
	ManagedBy hermesYAMLString `yaml:"managed_by"`
	BaseURL   hermesYAMLString `yaml:"base_url"`
}

func getHermesModelConfig(agent *model.Agent) (*dto.AgentModelConfig, error) {
	content, err := files.NewFileOp().GetContent(agent.ConfigPath)
	if err != nil {
		return nil, err
	}
	var cfg struct {
		Model struct {
			Provider hermesYAMLString `yaml:"provider"`
			Default  hermesYAMLString `yaml:"default"`
			BaseURL  hermesYAMLString `yaml:"base_url"`
			APIKey   hermesYAMLString `yaml:"api_key"`
		} `yaml:"model"`
		Terminal  hermesTerminalConfig `yaml:"terminal"`
		Timezone  hermesYAMLString     `yaml:"timezone"`
		Providers map[string]yaml.Node `yaml:"providers"`
	}
	if err := yaml.Unmarshal(content, &cfg); err != nil {
		return nil, err
	}
	current := hermesModelConfig{
		Provider: strings.TrimSpace(string(cfg.Model.Provider)),
		Default:  strings.TrimSpace(string(cfg.Model.Default)),
		BaseURL:  string(cfg.Model.BaseURL),
	}
	var custom hermesProviderEntry
	if name, named := strings.CutPrefix(current.Provider, "custom:"); named && name != "" {
		if entry, ok := cfg.Providers[name]; ok {
			if err := entry.Decode(&custom); err != nil {
				return nil, err
			}
		}
	}
	result := &dto.AgentModelConfig{Fallbacks: []string{}, Metadata: []dto.AgentModelMetadata{}}
	if current.Provider != "" || current.Default != "" {
		result.Unmatched = &dto.AgentUnmatchedModel{Provider: current.Provider, Model: current.Default}
	}
	if agent.AccountID == 0 {
		return result, nil
	}
	account, err := agentAccountRepo.GetFirst(repo.WithByID(agent.AccountID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	provider := resolveHermesProvider(account.Provider, account.APIType)
	if !matchesHermesProvider(current, custom, provider, account.BaseURL) {
		return result, nil
	}
	models, err := loadAgentAccountModels(account)
	if err != nil {
		return nil, err
	}
	result.AccountID = account.ID
	for _, item := range models {
		if current.Default != "" && resolveHermesModel(account.Provider, provider, item.ID) == current.Default {
			result.Model = item.ID
			result.Unmatched = nil
			break
		}
	}
	return result, nil
}

func matchesHermesProvider(current hermesModelConfig, custom hermesProviderEntry, expected, baseURL string) bool {
	if expected != "custom" {
		return current.Provider == expected
	}
	normalize := func(url string) string { return strings.TrimRight(strings.TrimSpace(url), "/") }
	if current.Provider == "custom" {
		return normalize(current.BaseURL) == normalize(baseURL)
	}
	url := strings.TrimSpace(string(custom.BaseURL))
	return custom.ManagedBy == "1panel" && (url == "" || normalize(url) == normalize(baseURL))
}

func resolveHermesEnvEntries(account *model.AgentAccount) []hermesEnvEntry {
	if account == nil {
		return nil
	}
	resolvedProvider := resolveHermesProvider(account.Provider, account.APIType)
	if resolvedProvider == "custom" {
		if account.APIKey == "" {
			return nil
		}
		return []hermesEnvEntry{
			{Key: "CUSTOM_API_KEY", Value: account.APIKey},
		}
	}
	apiKey := account.APIKey
	baseURL := account.BaseURL
	entries := make([]hermesEnvEntry, 0, 4)

	appendEntry := func(key, value string) {
		if key == "" || value == "" {
			return
		}
		entries = append(entries, hermesEnvEntry{Key: key, Value: value})
	}
	if resolvedProvider == "anthropic" {
		appendEntry("ANTHROPIC_API_KEY", apiKey)
		appendEntry("ANTHROPIC_BASE_URL", baseURL)
		return entries
	}

	switch account.Provider {
	case "openrouter":
		appendEntry("OPENROUTER_API_KEY", apiKey)
		appendEntry("OPENROUTER_BASE_URL", baseURL)
	case "anthropic":
		appendEntry("ANTHROPIC_API_KEY", apiKey)
		appendEntry("ANTHROPIC_BASE_URL", baseURL)
	case "gemini":
		appendEntry("GOOGLE_API_KEY", apiKey)
		appendEntry("GEMINI_API_KEY", apiKey)
		appendEntry("GEMINI_BASE_URL", baseURL)
	case "zai":
		appendEntry("GLM_API_KEY", apiKey)
		appendEntry("ZAI_API_KEY", apiKey)
		appendEntry("Z_AI_API_KEY", apiKey)
		appendEntry("GLM_BASE_URL", baseURL)
	case "kimi-coding", "moonshot":
		appendEntry("KIMI_API_KEY", apiKey)
		appendEntry("KIMI_BASE_URL", baseURL)
	case "kimi":
		appendEntry("KIMI_CN_API_KEY", apiKey)
		appendEntry("KIMI_BASE_URL", baseURL)
	case "minimax":
		appendEntry("MINIMAX_CN_API_KEY", apiKey)
		appendEntry("MINIMAX_CN_BASE_URL", baseURL)
	case "xiaomi":
		appendEntry("XIAOMI_API_KEY", apiKey)
		appendEntry("XIAOMI_BASE_URL", baseURL)
	case "deepseek":
		appendEntry("DEEPSEEK_API_KEY", apiKey)
		appendEntry("DEEPSEEK_BASE_URL", baseURL)
	case "bailian-coding-plan":
		appendEntry("DASHSCOPE_API_KEY", apiKey)
		appendEntry("DASHSCOPE_BASE_URL", baseURL)
	case "openai":
		appendEntry("OPENAI_API_KEY", apiKey)
		appendEntry("OPENAI_BASE_URL", baseURL)
	case "custom", "vllm":
		if account.APIType == "openai-completions" || account.APIType == "openai-responses" {
			appendEntry("OPENAI_API_KEY", apiKey)
			appendEntry("OPENAI_BASE_URL", baseURL)
		}
	default:
		if envKey := providercatalog.EnvKey(account.Provider); envKey != "" {
			appendEntry(envKey, apiKey)
		}
	}

	return entries
}

func writeHermesModelEnv(envPath string, account *model.AgentAccount) error {
	envMap, err := readAgentEnvMap(envPath)
	if err != nil {
		return err
	}
	for _, key := range hermesManagedModelEnvKeys() {
		delete(envMap, key)
	}
	entries := resolveHermesEnvEntries(account)
	order := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Key == "" || entry.Value == "" {
			continue
		}
		envMap[entry.Key] = entry.Value
		order = append(order, entry.Key)
	}
	return writeAgentEnvMap(envPath, envMap, order)
}

func hermesManagedModelEnvKeys() []string {
	keys := []string{
		"OPENROUTER_API_KEY",
		"OPENROUTER_BASE_URL",
		"ANTHROPIC_API_KEY",
		"ANTHROPIC_BASE_URL",
		"GOOGLE_API_KEY",
		"GEMINI_API_KEY",
		"GEMINI_BASE_URL",
		"GLM_API_KEY",
		"ZAI_API_KEY",
		"Z_AI_API_KEY",
		"GLM_BASE_URL",
		"KIMI_API_KEY",
		"KIMI_CN_API_KEY",
		"KIMI_BASE_URL",
		"MINIMAX_CN_API_KEY",
		"MINIMAX_CN_BASE_URL",
		"XIAOMI_API_KEY",
		"XIAOMI_BASE_URL",
		"DEEPSEEK_API_KEY",
		"DEEPSEEK_BASE_URL",
		"DASHSCOPE_API_KEY",
		"DASHSCOPE_BASE_URL",
		"OPENAI_API_KEY",
		"OPENAI_BASE_URL",
	}
	seen := make(map[string]struct{}, len(keys))
	result := make([]string, 0, len(keys))
	appendKey := func(key string) {
		if key == "" {
			return
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		result = append(result, key)
	}
	for _, key := range keys {
		appendKey(key)
	}
	for _, meta := range providercatalog.All() {
		appendKey(meta.EnvKey)
	}
	return result
}

func splitHermesEnvList(value string) []string {
	if value == "" {
		return []string{}
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		result = append(result, item)
	}
	return result
}

func joinHermesEnvList(values []string) string {
	if len(values) == 0 {
		return ""
	}
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		item := strings.TrimSpace(value)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		result = append(result, item)
	}
	return strings.Join(result, ",")
}

func firstHermesTelegramBotToken(bots []dto.AgentTelegramBot, defaultAccount string) string {
	for _, bot := range bots {
		if bot.AccountID == defaultAccount || bot.IsDefault {
			return bot.BotToken
		}
	}
	if len(bots) == 0 {
		return ""
	}
	return bots[0].BotToken
}

func firstHermesDiscordBotToken(bots []dto.AgentDiscordBot, defaultAccount string) string {
	for _, bot := range bots {
		if bot.AccountID == defaultAccount || bot.IsDefault {
			return bot.Token
		}
	}
	if len(bots) == 0 {
		return ""
	}
	return bots[0].Token
}

func extractHermesEnvBool(envMap map[string]string, key string, defaultValue bool) bool {
	value, ok := envMap[key]
	if !ok || value == "" {
		return defaultValue
	}
	return strings.EqualFold(value, "true")
}

func validateHermesPairingApproveResult(output string, err error) error {
	if strings.Contains(output, "Approved!") {
		return nil
	}
	if strings.Contains(output, "not found or expired for platform") {
		return buserr.New("ErrHermesPairingCodeUnavailable")
	}
	if err == nil {
		if strings.TrimSpace(output) == "" {
			return fmt.Errorf("unexpected hermes pairing approve result")
		}
		return errors.New(strings.TrimSpace(output))
	}
	if strings.Contains(err.Error(), "not found or expired for platform") {
		return buserr.New("ErrHermesPairingCodeUnavailable")
	}
	return err
}
