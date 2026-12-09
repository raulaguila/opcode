// Package config manages application configuration from various sources.
package config

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/raulaguila/opcode/internal/logging"
	"github.com/spf13/viper"
)

// MCPType defines the type of MCP (Model Control Protocol) server.
type MCPType string

// Supported MCP types
const (
	MCPStdio MCPType = "stdio"
	MCPSse   MCPType = "sse"
	MCPHTTP  MCPType = "http"
)

// MCPServer defines the configuration for a Model Control Protocol server.
type MCPServer struct {
	Command    string            `json:"command"`
	Env        []string          `json:"env"`
	Args       []string          `json:"args"`
	Type       MCPType           `json:"type"`
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers"`
	HeadersEnv map[string]string `json:"headersEnv,omitempty"`
	EnvVars    map[string]string `json:"envVars,omitempty"`
	Disabled   bool              `json:"disabled,omitempty"`
	OAuth      *MCPOAuthConfig   `json:"oauth,omitempty"`
}

type AgentName string

const (
	AgentCoder      AgentName = "coder"
	AgentSummarizer AgentName = "summarizer"
	AgentTask       AgentName = "task"
	AgentTitle      AgentName = "title"
	// AgentReview is optional: a stronger model for the audit's review alone.
	AgentReview AgentName = "review"
)

// Agent defines configuration for different LLM models and their token limits.
type Agent struct {
	Model           models.ModelID `json:"model"`
	MaxTokens       int64          `json:"maxTokens"`
	ReasoningEffort string         `json:"reasoningEffort"` // For openai models low,medium,heigh
}

// Provider defines configuration for an LLM provider.
type Provider struct {
	TLSInsecure      bool   `json:"tlsInsecure,omitempty"`
	APIKey           string `json:"apiKey"`
	APIKeyEnv        string `json:"apiKeyEnv,omitempty"`
	APIKeyRef        string `json:"apiKeyRef,omitempty"`
	Disabled         bool   `json:"disabled"`
	BaseURL          string `json:"baseURL,omitempty"` // OpenAI-compatible local API endpoint
	API              string `json:"api,omitempty"`
	ContextWindow    int64  `json:"contextWindow,omitempty"`
	DefaultMaxTokens int64  `json:"defaultMaxTokens,omitempty"`
}

// Data defines storage configuration.
type Data struct {
	Directory string `json:"directory,omitempty"`
}

// LSPConfig defines configuration for Language Server Protocol integration.
type LSPConfig struct {
	FileTypes   []string `json:"fileTypes,omitempty"`
	RootMarkers []string `json:"rootMarkers,omitempty"`
	Disabled    bool     `json:"disabled"`
	Command     string   `json:"command"`
	Args        []string `json:"args"`
	Options     any      `json:"options"`
}

// TUIConfig defines the configuration for the Terminal User Interface.
type TUIConfig struct {
	ProseWidth    int               `json:"proseWidth,omitempty"`
	Theme         string            `json:"theme,omitempty"`
	Language      string            `json:"language,omitempty"`
	Notifications string            `json:"notifications,omitempty"`
	Keybindings   map[string]string `json:"keybindings,omitempty"`
}

// Preferences are user choices; resolved credentials never belong here.
type Preferences struct {
	ResumeLast     bool             `json:"resumeLast,omitempty"`
	ShowProcess    *bool            `json:"showProcess,omitempty"`
	FavoriteModels []models.ModelID `json:"favoriteModels,omitempty"`
	RecentModels   []models.ModelID `json:"recentModels,omitempty"`
}

func (p Preferences) ProcessVisible() bool { return p.ShowProcess != nil && *p.ShowProcess }

// ShellConfig defines the configuration for the shell used by the bash tool.
type ShellConfig struct {
	Path string   `json:"path,omitempty"`
	Args []string `json:"args,omitempty"`
}

// Security settings are loaded only from the user's global configuration.
type SecurityConfig struct {
	Sandbox        string   `json:"sandbox,omitempty"`
	AllowNetwork   bool     `json:"allowNetwork,omitempty"`
	AllowedDomains []string `json:"allowedDomains,omitempty"`
	// Registries names one mirror per ecosystem: go, npm or pip.
	Registries          map[string]string `json:"registries,omitempty"`
	AllowPrivateNetwork bool              `json:"allowPrivateNetwork,omitempty"`
	EnvAllow            []string          `json:"envAllow,omitempty"`
	ReadOnlyPaths       []string          `json:"readOnlyPaths,omitempty"`
	DenyPaths           []string          `json:"denyPaths,omitempty"`
}
type CheckConfig struct {
	Command string `json:"command"`
	Timeout int    `json:"timeout,omitempty"`
}

// Config is the main configuration structure for the application.
type Config struct {
	SchemaVersion    int                               `json:"schemaVersion,omitempty"`
	Data             Data                              `json:"data"`
	WorkingDir       string                            `json:"wd,omitempty"`
	MCPServers       map[string]MCPServer              `json:"mcpServers,omitempty"`
	Models           map[models.ModelID]models.Model   `json:"models,omitempty"`
	Providers        map[models.ModelProvider]Provider `json:"providers,omitempty"`
	ProviderProfiles map[string]ProviderProfile        `json:"providerProfiles,omitempty"`
	Preferences      Preferences                       `json:"preferences,omitempty"`
	LSP              map[string]LSPConfig              `json:"lsp,omitempty"`
	Agents           map[AgentName]Agent               `json:"agents,omitempty"`
	Debug            bool                              `json:"debug,omitempty"`
	DebugLSP         bool                              `json:"debugLSP,omitempty"`
	ContextPaths     []string                          `json:"contextPaths,omitempty"`
	TUI              TUIConfig                         `json:"tui"`
	Shell            ShellConfig                       `json:"shell,omitempty"`
	Security         SecurityConfig                    `json:"security,omitempty"`
	Checks           map[string]CheckConfig            `json:"checks,omitempty"`
	Runtime          RuntimeConfig                     `json:"runtime,omitempty"`
	Extensions       ExtensionsConfig                  `json:"extensions,omitempty"`
	Index            IndexConfig                       `json:"index,omitempty"`
	AutoCompact      bool                              `json:"autoCompact,omitempty"`
}

// Application constants
const (
	defaultLogLevel = "info"
	appName         = "opcode"

	MaxTokensFallbackDefault = 4096
)

var defaultContextPaths = []string{
	"AGENTS.md",
	".github/copilot-instructions.md",
	".cursorrules",
	".cursor/rules/",
	"CLAUDE.md",
	"CLAUDE.local.md",
	"opcode.md",
	"opcode.local.md",
	"Opcode.md",
	"Opcode.local.md",
	"OPCODE.md",
	"OPCODE.local.md",
}

// Global configuration instance
var cfg *Config

// ValidateStartup requires the agents used by the application. Loading settings
// alone remains possible without credentials, e.g. for tooling and setup.
func (c *Config) ValidateStartup() error {
	for _, name := range []AgentName{AgentCoder, AgentTitle, AgentSummarizer, AgentTask} {
		if c == nil || c.Agents[name].Model == "" {
			return fmt.Errorf("no model configured for agent %q: set LOCAL_ENDPOINT for Ollama/LM Studio, set a provider API key (e.g. OPENAI_API_KEY or ANTHROPIC_API_KEY), or configure providers and agents.coder.model in ~/.opcode/config.json%s", name, missingKeyHint())
		}
	}
	return nil
}

// Load initializes the configuration from environment variables and config files.
// If debug is true, debug mode is enabled and log level is set to debug.
// It returns an error if configuration loading fails.
func Load(workingDir string, debug bool) (*Config, error) {
	return loadConfiguration(workingDir, debug, true)
}

// LoadOffline loads configuration for a standalone diagnostic command. It
// does not discover local models, start integrations or create debug logs.
// Application startup continues to use the cached Load path.
func LoadOffline(workingDir string) (*Config, error) {
	return loadConfiguration(workingDir, false, false)
}

func loadConfiguration(workingDir string, debug, discoverLocal bool) (*Config, error) {
	if cfg != nil {
		return cfg, nil
	}
	// Standalone offline diagnostics and explicitly supplied configurations are
	// read-only. Normal startup creates the canonical file from legacy global
	// settings or a safe editable provider template, plus a separate reference.
	if err := ensureStartupConfigTemplates(discoverLocal); err != nil {
		return nil, err
	}

	cfg = &Config{
		WorkingDir: workingDir,
		MCPServers: make(map[string]MCPServer),
		Providers:  make(map[models.ModelProvider]Provider),
		LSP:        make(map[string]LSPConfig),
	}

	configureViper()
	setDefaults(debug)

	// Read global config
	if err := validateCurrentConfigFile(); err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	if err := readConfig(viper.ReadInConfig()); err != nil {
		return cfg, err
	}
	if err := validateCurrentConfigFile(); err != nil {
		return nil, err
	}

	// Repository configuration cannot weaken the user's execution policy.
	trusted, err := loadTrustedProjectConfiguration(workingDir)
	if err != nil {
		return nil, err
	}
	setProviderDefaults()

	// Apply configuration to the struct
	if err := viper.Unmarshal(cfg); err != nil {
		return cfg, fmt.Errorf("failed to unmarshal config: %w", err)
	}
	if err := decodeLoadedConfiguration(workingDir); err != nil {
		return nil, err
	}
	if err := applyTrustedConfigOptions(trusted); err != nil {
		return nil, err
	}
	if err := registerModels(cfg.Models); err != nil {
		cfg = nil
		return nil, err
	}
	if err := configureLocalProvider(discoverLocal); err != nil {
		cfg = nil
		return nil, err
	}
	restrictProjectAgentModels(trusted)

	if discoverLocal {
		refreshAutomaticContexts()
	}
	applyDefaultValues()
	if err := configureLoadedLogging(discoverLocal); err != nil {
		return cfg, err
	}
	// Validate configuration
	if err := Validate(); err != nil {
		return cfg, fmt.Errorf("config validation failed: %w", err)
	}

	// Override the max tokens for title agent
	if title, ok := cfg.Agents[AgentTitle]; ok {
		title.MaxTokens = 80
		cfg.Agents[AgentTitle] = title
	}
	return cfg, nil
}

// configureViper sets up viper's configuration paths and environment variables.
func configureViper() {
	explicitFile := viper.ConfigFileUsed()
	viper.SetConfigName("config")
	viper.SetConfigType("json")
	if explicitFile != "" {
		viper.SetConfigFile(explicitFile)
	} else if path, exists := globalConfigPath(); exists {
		viper.SetConfigFile(path)
	}
	viper.AddConfigPath("$HOME/.opcode")
	viper.SetEnvPrefix(strings.ToUpper(appName))
	viper.AllowEmptyEnv(true)
	viper.AutomaticEnv()
	bindCompatibleEnvironment(viper.GetViper())
}

// setDefaults configures default values for configuration options.
func setDefaults(debug bool) {
	viper.SetDefault("data.directory", defaultDataPath(cfg.WorkingDir))
	viper.SetDefault("contextPaths", defaultGuidancePaths(cfg.WorkingDir))
	viper.SetDefault("tui.theme", "opcode")
	viper.SetDefault("autoCompact", true)

	// Set default shell from environment or fallback to /bin/bash
	shellPath := os.Getenv("SHELL")
	if shellPath == "" {
		shellPath = "/bin/bash"
	}
	viper.SetDefault("shell.path", shellPath)
	viper.SetDefault("shell.args", []string{})

	if debug {
		viper.SetDefault("debug", true)
		viper.Set("log.level", "debug")
	} else {
		viper.SetDefault("debug", false)
		viper.SetDefault("log.level", defaultLogLevel)
	}
}

// setProviderDefaults configures LLM provider defaults based on provider provided by
// environment variables and configuration file.
func setProviderDefaults() {
	// Resolve a named credential for default selection without installing a Viper
	// nested override. An override of providers.<id>.apiKey hides sibling fields
	// during Unmarshal. configureProviders resolves the actual secret after decode.
	providerKey := func(id string) string {
		if name := viper.GetString("providers." + id + ".apiKeyEnv"); name != "" {
			return Environment(name)
		}
		return viper.GetString("providers." + id + ".apiKey")
	}
	seedProviderDefaultCredentials()
	// An explicitly selected local endpoint must not pick a remote provider's
	// defaults just because credentials for that provider happen to exist.
	if !viper.GetBool("providers.local.disabled") && (os.Getenv("LOCAL_ENDPOINT") != "" || viper.GetString("providers.local.baseURL") != "") {
		return
	}

	// Use this order to set the default models
	// 1. Copilot
	// 2. Anthropic
	// 3. OpenAI
	// 4. Google Gemini
	// 5. Groq
	// 6. OpenRouter
	// 7. AWS Bedrock
	// 8. Azure
	// 9. Google Cloud VertexAI

	// copilot configuration
	if key := providerKey("copilot"); strings.TrimSpace(key) != "" {
		viper.SetDefault("agents.coder.model", models.CopilotGPT4o)
		viper.SetDefault("agents.summarizer.model", models.CopilotGPT4o)
		viper.SetDefault("agents.task.model", models.CopilotGPT4o)
		viper.SetDefault("agents.title.model", models.CopilotGPT4o)
		return
	}

	// Anthropic configuration
	if key := providerKey("anthropic"); strings.TrimSpace(key) != "" {
		viper.SetDefault("agents.coder.model", models.Claude4Sonnet)
		viper.SetDefault("agents.summarizer.model", models.Claude4Sonnet)
		viper.SetDefault("agents.task.model", models.Claude4Sonnet)
		viper.SetDefault("agents.title.model", models.Claude4Sonnet)
		return
	}

	// OpenAI configuration
	if key := providerKey("openai"); strings.TrimSpace(key) != "" {
		viper.SetDefault("agents.coder.model", models.GPT41)
		viper.SetDefault("agents.summarizer.model", models.GPT41)
		viper.SetDefault("agents.task.model", models.GPT41Mini)
		viper.SetDefault("agents.title.model", models.GPT41Mini)
		return
	}

	// Google Gemini configuration
	if key := providerKey("gemini"); strings.TrimSpace(key) != "" {
		viper.SetDefault("agents.coder.model", models.Gemini25)
		viper.SetDefault("agents.summarizer.model", models.Gemini25)
		viper.SetDefault("agents.task.model", models.Gemini25Flash)
		viper.SetDefault("agents.title.model", models.Gemini25Flash)
		return
	}

	// Groq configuration
	if key := providerKey("groq"); strings.TrimSpace(key) != "" {
		viper.SetDefault("agents.coder.model", models.QWENQwq)
		viper.SetDefault("agents.summarizer.model", models.QWENQwq)
		viper.SetDefault("agents.task.model", models.QWENQwq)
		viper.SetDefault("agents.title.model", models.QWENQwq)
		return
	}

	// OpenRouter configuration
	if key := providerKey("openrouter"); strings.TrimSpace(key) != "" {
		viper.SetDefault("agents.coder.model", models.OpenRouterClaude37Sonnet)
		viper.SetDefault("agents.summarizer.model", models.OpenRouterClaude37Sonnet)
		viper.SetDefault("agents.task.model", models.OpenRouterClaude37Sonnet)
		viper.SetDefault("agents.title.model", models.OpenRouterClaude35Haiku)
		return
	}

	// XAI configuration
	if key := providerKey("xai"); strings.TrimSpace(key) != "" {
		viper.SetDefault("agents.coder.model", models.XAIGrok3Beta)
		viper.SetDefault("agents.summarizer.model", models.XAIGrok3Beta)
		viper.SetDefault("agents.task.model", models.XAIGrok3Beta)
		viper.SetDefault("agents.title.model", models.XAiGrok3MiniFastBeta)
		return
	}

	// AWS Bedrock configuration
	if hasAWSCredentials() {
		viper.SetDefault("agents.coder.model", models.BedrockClaude37Sonnet)
		viper.SetDefault("agents.summarizer.model", models.BedrockClaude37Sonnet)
		viper.SetDefault("agents.task.model", models.BedrockClaude37Sonnet)
		viper.SetDefault("agents.title.model", models.BedrockClaude37Sonnet)
		return
	}

	// Azure OpenAI configuration
	if os.Getenv("AZURE_OPENAI_ENDPOINT") != "" {
		viper.SetDefault("agents.coder.model", models.AzureGPT41)
		viper.SetDefault("agents.summarizer.model", models.AzureGPT41)
		viper.SetDefault("agents.task.model", models.AzureGPT41Mini)
		viper.SetDefault("agents.title.model", models.AzureGPT41Mini)
		return
	}

	// Google Cloud VertexAI configuration
	if hasVertexAICredentials() {
		viper.SetDefault("agents.coder.model", models.VertexAIGemini25)
		viper.SetDefault("agents.summarizer.model", models.VertexAIGemini25)
		viper.SetDefault("agents.task.model", models.VertexAIGemini25Flash)
		viper.SetDefault("agents.title.model", models.VertexAIGemini25Flash)
		return
	}
}

// hasAWSCredentials checks if AWS credentials are available in the environment.
func hasAWSCredentials() bool {
	// Check for explicit AWS credentials
	if os.Getenv("AWS_ACCESS_KEY_ID") != "" && os.Getenv("AWS_SECRET_ACCESS_KEY") != "" {
		return true
	}

	// Check for AWS profile
	if os.Getenv("AWS_PROFILE") != "" || os.Getenv("AWS_DEFAULT_PROFILE") != "" {
		return true
	}

	// Check for AWS region
	if os.Getenv("AWS_REGION") != "" || os.Getenv("AWS_DEFAULT_REGION") != "" {
		return true
	}

	// Check if running on EC2 with instance profile
	if os.Getenv("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI") != "" ||
		os.Getenv("AWS_CONTAINER_CREDENTIALS_FULL_URI") != "" {
		return true
	}

	return false
}

// hasVertexAICredentials checks if VertexAI credentials are available in the environment.
func hasVertexAICredentials() bool {
	// Check for explicit VertexAI parameters
	if os.Getenv("VERTEXAI_PROJECT") != "" && os.Getenv("VERTEXAI_LOCATION") != "" {
		return true
	}
	// Check for Google Cloud project and location
	if os.Getenv("GOOGLE_CLOUD_PROJECT") != "" && (os.Getenv("GOOGLE_CLOUD_REGION") != "" || os.Getenv("GOOGLE_CLOUD_LOCATION") != "") {
		return true
	}
	return false
}

func hasCopilotCredentials() bool {
	// Check for explicit Copilot parameters
	if token, _ := LoadGitHubToken(); token != "" {
		return true
	}
	return false
}

// readConfig handles the result of reading a configuration file.
func readConfig(err error) error {
	if err == nil {
		return nil
	}

	// It's okay if the config file doesn't exist
	if _, ok := err.(viper.ConfigFileNotFoundError); ok {
		return nil
	}

	return fmt.Errorf("failed to read config: %w", err)
}

// mergeLocalConfig loads and merges configuration from the local directory.
func mergeLocalConfig(workingDir string) error {
	local := viper.New()
	local.SetConfigFile(ProjectConfigPath(workingDir))
	local.SetConfigType("json")
	if err := local.ReadInConfig(); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("failed to read project configuration: %w", err)
	}
	settings := local.AllSettings()
	// A cloned repository must not reach the user's keys, start processes or
	// move stored data, so these keys are honored only in the global file.
	for _, key := range []string{"providers", "providerprofiles", "data", "lsp", "mcpservers", "shell"} {
		if _, ignored := settings[key]; ignored {
			logging.Warn("project configuration ignored; set it in the global file", "key", key)
			delete(settings, key)
		}
	}
	if local.InConfig("models") {
		settings["models"] = projectModels(local.GetStringMap("models"))
	}
	return viper.MergeConfigMap(settings)
}

// projectModels keeps project definitions that add a model from a provider the
// global file configures (or a local server). Redefining an existing ID would
// silently reroute a model the user already chose.
func projectModels(definitions map[string]any) map[string]any {
	global := viper.GetStringMap("models")
	kept := make(map[string]any, len(definitions))
	for id, raw := range definitions {
		definition, _ := raw.(map[string]any)
		provider, _ := definition["provider"].(string)
		profile, _ := definition["provider_profile"].(string)
		_, redefined := global[id]
		_, builtin := models.SupportedModels[models.ModelID(id)]
		allowed := provider == string(models.ProviderLocal) || provider != "" && viper.IsSet("providers."+provider)
		if profile != "" {
			allowed = viper.IsSet("providerprofiles." + profile)
		}
		if redefined || builtin || !allowed {
			logging.WarnPersist("project model definition ignored; define it in the global file", "model", id, "provider", provider)
			continue
		}
		kept[id] = raw
	}
	return kept
}

// applyDefaultValues sets default values for configuration fields that need processing.
func applyDefaultValues() {
	// Set default MCP type if not specified
	for k, v := range cfg.MCPServers {
		if v.Type == "" {
			v.Type = MCPStdio
			cfg.MCPServers[k] = v
		}
	}
}

// It validates model IDs and providers, ensuring they are supported.
func validateAgent(cfg *Config, name AgentName, agent Agent) error {
	// Check if model exists
	// Discovery publishes supported catalog models before validation; unknown
	// definitions retain the existing provider fallback behavior.
	model, modelExists := models.SupportedModels[agent.Model]
	if !modelExists {
		logging.Warn("unsupported model configured, reverting to default",
			"agent", name,
			"configured_model", agent.Model)

		// Set default model based on available providers
		return fallbackValidatedAgent(cfg, name)
	}

	// Check if provider for the model is configured
	provider := model.Provider
	providerCfg, providerExists, err := agentModelProvider(cfg, name, model)
	if err != nil {
		return err
	}
	noEndpoint := provider == models.ProviderLocal && providerCfg.BaseURL == "" && os.Getenv("LOCAL_ENDPOINT") == ""
	if !providerExists {
		// Provider not configured, check if we have environment variables
		apiKey := getProviderAPIKey(provider)
		if apiKey == "" && (provider != models.ProviderLocal || noEndpoint) {
			logging.Warn("provider not configured for model, reverting to default",
				"agent", name,
				"model", agent.Model,
				"provider", provider)

			// Set default model based on available providers
			if err := fallbackValidatedAgent(cfg, name); err != nil {
				return err
			}
		} else {
			// Add provider with API key from environment
			cfg.Providers[provider] = Provider{
				APIKey: apiKey,
			}
			logging.Info("added provider from environment", "provider", provider)
		}
	} else if noEndpoint || providerCfg.Disabled || (providerCfg.APIKey == "" && providerCfg.APIKeyRef == "" && requiresAPIKey(provider)) {
		// Provider is disabled or has no API key
		logging.Warn("provider is disabled or has no API key, reverting to default",
			"agent", name,
			"model", agent.Model,
			"provider", provider)

		// Set default model based on available providers
		if err := fallbackValidatedAgent(cfg, name); err != nil {
			return err
		}
	}

	if cfg.Agents[name].Model == "" {
		return nil
	}
	validateAgentTokenBudget(cfg, name, agent, model)
	return validateAgentReasoning(cfg, name, agent, model, provider)
}

// Validate checks if the configuration is valid and applies defaults where needed.
func Validate() error {
	if cfg == nil {
		return fmt.Errorf("config not loaded")
	}

	inheritUnspecifiedAgents()
	// Validate agent models
	for name, agent := range cfg.Agents {
		if err := validateAgent(cfg, name, agent); err != nil {
			return err
		}
	}

	// Validate providers
	for provider, providerCfg := range cfg.Providers {
		if providerCfg.APIKey == "" && providerCfg.APIKeyRef == "" && !providerCfg.Disabled && requiresAPIKey(provider) {
			logging.Warn("provider has no API key, marking as disabled", "provider", provider)
			providerCfg.Disabled = true
			cfg.Providers[provider] = providerCfg
		}
	}

	// Validate LSP configurations
	for language, lspConfig := range cfg.LSP {
		if lspConfig.Command == "" && !lspConfig.Disabled {
			logging.Warn("LSP configuration has no command, marking as disabled", "language", language)
			lspConfig.Disabled = true
			cfg.LSP[language] = lspConfig
		}
	}

	return nil
}

// getProviderAPIKey gets the API key for a provider from environment variables
func getProviderAPIKey(provider models.ModelProvider) string {
	switch provider {
	case models.ProviderAnthropic:
		return os.Getenv("ANTHROPIC_API_KEY")
	case models.ProviderOpenAI:
		return os.Getenv("OPENAI_API_KEY")
	case models.ProviderGemini:
		return os.Getenv("GEMINI_API_KEY")
	case models.ProviderGROQ:
		return os.Getenv("GROQ_API_KEY")
	case models.ProviderAzure:
		return os.Getenv("AZURE_OPENAI_API_KEY")
	case models.ProviderOpenRouter:
		return os.Getenv("OPENROUTER_API_KEY")
	case models.ProviderBedrock:
		if hasAWSCredentials() {
			return "aws-credentials-available"
		}
	case models.ProviderVertexAI:
		if hasVertexAICredentials() {
			return "vertex-ai-credentials-available"
		}
	}
	return ""
}

// setDefaultModelForAgent sets a default model for an agent based on available providers
func setDefaultModelForAgent(agent AgentName) bool {
	if hasCopilotCredentials() {
		cfg.Agents[agent] = fallbackAgentDefinition(agent, models.CopilotGPT4o, models.CopilotGPT4o, "")
		return true
	}
	if os.Getenv("ANTHROPIC_API_KEY") != "" {
		cfg.Agents[agent] = fallbackAgentDefinition(agent, models.Claude37Sonnet, models.Claude37Sonnet, "")
		return true
	}
	if os.Getenv("OPENAI_API_KEY") != "" {
		cfg.Agents[agent] = defaultOpenAIAgent(agent)
		return true
	}
	if os.Getenv("OPENROUTER_API_KEY") != "" {
		cfg.Agents[agent] = defaultOpenRouterAgent(agent)
		return true
	}
	if os.Getenv("GEMINI_API_KEY") != "" {
		cfg.Agents[agent] = fallbackAgentDefinition(agent, models.Gemini25, models.Gemini25Flash, "")
		return true
	}
	if os.Getenv("GROQ_API_KEY") != "" {
		cfg.Agents[agent] = fallbackAgentDefinition(agent, models.QWENQwq, models.QWENQwq, "")
		return true
	}
	if hasAWSCredentials() {
		cfg.Agents[agent] = fallbackAgentDefinition(agent, models.BedrockClaude37Sonnet, models.BedrockClaude37Sonnet, "medium")
		return true
	}
	if hasVertexAICredentials() {
		cfg.Agents[agent] = fallbackAgentDefinition(agent, models.VertexAIGemini25, models.VertexAIGemini25Flash, "")
		return true
	}
	return false
}

func updateCfgFile(updateCfg func(config *Config)) error {
	if cfg == nil {
		return fmt.Errorf("config not loaded")
	}

	// Get the config file path
	configFile := viper.ConfigFileUsed()
	var configData []byte
	if configFile == "" {
		configFile = configuredFilePath()
		if configFile == "" {
			return fmt.Errorf("cannot determine configuration path")
		}
		data, err := os.ReadFile(configFile)
		if err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("failed to read config file: %w", err)
		}
		if os.IsNotExist(err) {
			if err := os.MkdirAll(filepath.Dir(configFile), 0700); err != nil {
				return err
			}
			data = []byte(`{}`)
		}
		configData = data
	} else {
		// Read the existing config file
		data, err := os.ReadFile(configFile)
		if err != nil {
			return fmt.Errorf("failed to read config file: %w", err)
		}
		configData = data
	}

	return patchConfigFile(configFile, configData, updateCfg)
}

// Get returns the current configuration.
// It's safe to call this function multiple times.
func Get() *Config {
	return cfg
}

// WorkingDirectory returns the current working directory from the configuration.
func WorkingDirectory() string {
	if cfg == nil {
		panic("config not loaded")
	}
	return cfg.WorkingDir
}

// UpdateTheme updates the theme in the configuration and writes it to the config file.
func UpdateTheme(themeName string) error {
	if cfg == nil {
		return fmt.Errorf("config not loaded")
	}

	// Update the in-memory config
	cfg.TUI.Theme = themeName

	// Update the file config
	return updateCfgFile(func(config *Config) {
		config.TUI.Theme = themeName
	})
}

// Tries to load Github token from all possible locations
func LoadGitHubToken() (string, error) {
	// First check environment variable
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		return token, nil
	}

	configDir := copilotConfigDirectory()
	// Try both hosts.json and apps.json files
	filePaths := []string{
		filepath.Join(configDir, "github-copilot", "hosts.json"),
		filepath.Join(configDir, "github-copilot", "apps.json"),
	}

	for _, filePath := range filePaths {
		data, err := os.ReadFile(filePath)
		if err != nil {
			continue
		}

		var config map[string]map[string]any
		if err := json.Unmarshal(data, &config); err != nil {
			continue
		}

		for key, value := range config {
			if strings.Contains(key, "github.com") {
				if oauthToken, ok := value["oauth_token"].(string); ok {
					return oauthToken, nil
				}
			}
		}
	}

	return "", fmt.Errorf("GitHub token not found in standard locations")
}

func copilotConfigDirectory() string {
	// Get config directory
	var configDir string
	if xdgConfig := os.Getenv("XDG_CONFIG_HOME"); xdgConfig != "" {
		configDir = xdgConfig
	} else if runtime.GOOS == "windows" {
		if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			configDir = localAppData
		} else {
			configDir = filepath.Join(os.Getenv("HOME"), "AppData", "Local")
		}
	} else {
		configDir = filepath.Join(os.Getenv("HOME"), ".config")
	}

	return configDir
}

func inheritUnspecifiedAgents() {
	// A single coder configuration is sufficient. Keep explicit auxiliary
	// agents and inherit the coder's model for any roles left unspecified.
	if coder, ok := cfg.Agents[AgentCoder]; ok && coder.Model != "" {
		for _, name := range []AgentName{AgentTitle, AgentSummarizer, AgentTask} {
			if _, exists := cfg.Agents[name]; !exists {
				cfg.Agents[name] = coder
			}
		}
	}

}

func seedProviderDefaultCredentials() {
	// Set all API keys we can find in the environment
	// Note: Viper does not default if the json apiKey is ""
	if apiKey := os.Getenv("ANTHROPIC_API_KEY"); apiKey != "" {
		viper.SetDefault("providers.anthropic.apiKey", apiKey)
	}
	if apiKey := os.Getenv("OPENAI_API_KEY"); apiKey != "" {
		viper.SetDefault("providers.openai.apiKey", apiKey)
	}
	if apiKey := os.Getenv("GEMINI_API_KEY"); apiKey != "" {
		viper.SetDefault("providers.gemini.apiKey", apiKey)
	}
	if apiKey := os.Getenv("GROQ_API_KEY"); apiKey != "" {
		viper.SetDefault("providers.groq.apiKey", apiKey)
	}
	if apiKey := os.Getenv("OPENROUTER_API_KEY"); apiKey != "" {
		viper.SetDefault("providers.openrouter.apiKey", apiKey)
	}
	if apiKey := os.Getenv("XAI_API_KEY"); apiKey != "" {
		viper.SetDefault("providers.xai.apiKey", apiKey)
	}
	if apiKey := os.Getenv("LOCAL_API_KEY"); apiKey != "" {
		viper.SetDefault("providers.local.apiKey", apiKey)
	}
	if apiKey := os.Getenv("AZURE_OPENAI_ENDPOINT"); apiKey != "" {
		// api-key may be empty when using Entra ID credentials – that's okay
		viper.SetDefault("providers.azure.apiKey", os.Getenv("AZURE_OPENAI_API_KEY"))
	}
	if apiKey, err := LoadGitHubToken(); err == nil && apiKey != "" {
		viper.SetDefault("providers.copilot.apiKey", apiKey)
		if viper.GetString("providers.copilot.apiKey") == "" {
			viper.Set("providers.copilot.apiKey", apiKey)
		}
	}
}

func defaultOpenAIAgent(agent AgentName) Agent {

	var model models.ModelID
	maxTokens := int64(5000)
	reasoningEffort := ""

	switch agent {
	case AgentTitle:
		model = models.GPT41Mini
		maxTokens = 80
	case AgentTask:
		model = models.GPT41Mini
	default:
		model = models.GPT41
	}

	// Check if model supports reasoning
	if modelInfo, ok := models.SupportedModels[model]; ok && modelInfo.CanReason {
		reasoningEffort = "medium"
	}

	return Agent{
		Model:           model,
		MaxTokens:       maxTokens,
		ReasoningEffort: reasoningEffort,
	}

}

func defaultOpenRouterAgent(agent AgentName) Agent {

	var model models.ModelID
	maxTokens := int64(5000)
	reasoningEffort := ""

	switch agent {
	case AgentTitle:
		model = models.OpenRouterClaude35Haiku
		maxTokens = 80
	case AgentTask:
		model = models.OpenRouterClaude37Sonnet
	default:
		model = models.OpenRouterClaude37Sonnet
	}

	// Check if model supports reasoning
	if modelInfo, ok := models.SupportedModels[model]; ok && modelInfo.CanReason {
		reasoningEffort = "medium"
	}

	return Agent{
		Model:           model,
		MaxTokens:       maxTokens,
		ReasoningEffort: reasoningEffort,
	}

}

func validateAgentTokenBudget(cfg *Config, name AgentName, agent Agent, model models.Model) {
	// Validate max tokens
	if agent.MaxTokens <= 0 {
		logging.Warn("invalid max tokens, setting to default",
			"agent", name,
			"model", agent.Model,
			"max_tokens", agent.MaxTokens)

		// Update the agent with default max tokens
		updatedAgent := cfg.Agents[name]
		if model.DefaultMaxTokens > 0 {
			updatedAgent.MaxTokens = model.DefaultMaxTokens
		} else {
			updatedAgent.MaxTokens = MaxTokensFallbackDefault
		}
		cfg.Agents[name] = updatedAgent
	} else if model.ContextWindow > 0 && agent.MaxTokens > model.ContextWindow/2 {
		// Ensure max tokens doesn't exceed half the context window (reasonable limit)
		logging.Warn("max tokens exceeds half the context window, adjusting",
			"agent", name,
			"model", agent.Model,
			"max_tokens", agent.MaxTokens,
			"context_window", model.ContextWindow)

		// Update the agent with adjusted max tokens
		updatedAgent := cfg.Agents[name]
		updatedAgent.MaxTokens = model.ContextWindow / 2
		cfg.Agents[name] = updatedAgent
	}

}

func validateAgentReasoning(cfg *Config, name AgentName, agent Agent, model models.Model, provider models.ModelProvider) error {
	// Explicit capability metadata takes precedence over legacy defaults.
	if choices := model.ReasoningChoices(); len(choices) > 0 {
		return validateAdvertisedReasoning(name, agent.ReasoningEffort, choices)
	}
	// Validate reasoning effort for models that support reasoning
	if model.CanReason && provider == models.ProviderOpenAI {
		if agent.ReasoningEffort == "" {
			// Set default reasoning effort for models that support it
			logging.Info("setting default reasoning effort for model that supports reasoning",
				"agent", name,
				"model", agent.Model)

			// Update the agent with default reasoning effort
			updatedAgent := cfg.Agents[name]
			updatedAgent.ReasoningEffort = "medium"
			cfg.Agents[name] = updatedAgent
		} else {
			// Check if reasoning effort is valid (low, medium, high)
			effort := strings.ToLower(agent.ReasoningEffort)
			if effort != "none" && effort != "minimal" && effort != "low" && effort != "medium" && effort != "high" && effort != "xhigh" {
				logging.Warn("invalid reasoning effort, setting to medium",
					"agent", name,
					"model", agent.Model,
					"reasoning_effort", agent.ReasoningEffort)

				// Update the agent with valid reasoning effort
				updatedAgent := cfg.Agents[name]
				updatedAgent.ReasoningEffort = "medium"
				cfg.Agents[name] = updatedAgent
			}
		}
	} else if !model.CanReason && agent.ReasoningEffort != "" {
		// Model doesn't support reasoning but reasoning effort is set
		logging.Warn("model doesn't support reasoning but reasoning effort is set, ignoring",
			"agent", name,
			"model", agent.Model,
			"reasoning_effort", agent.ReasoningEffort)

		// Update the agent to remove reasoning effort
		updatedAgent := cfg.Agents[name]
		updatedAgent.ReasoningEffort = ""
		cfg.Agents[name] = updatedAgent
	}

	return nil
}

func fallbackAgentDefinition(name AgentName, model, title models.ModelID, effort string) Agent {
	maxTokens := int64(5000)
	if name == AgentTitle {
		model = title
		maxTokens = 80
	}
	return Agent{Model: model, MaxTokens: maxTokens, ReasoningEffort: effort}
}

// localModel reports a model served by a local server, known or not yet discovered.
func localModel(cfg *Config, id models.ModelID) bool {
	if model, ok := models.SupportedModels[id]; ok && model.Provider == models.ProviderLocal {
		return true
	}
	prefix, _, _ := strings.Cut(string(id), ".")
	return prefix == string(models.ProviderLocal) || cfg.ProviderProfiles[prefix].Backend == models.ProviderLocal
}

func fallbackValidatedAgent(cfg *Config, name AgentName) error {
	// A user who chose a local model must never be switched to a remote one.
	if localModel(cfg, cfg.Agents[name].Model) || !setDefaultModelForAgent(name) {
		// No model is a valid state: the interface opens setup, and -p refuses
		// it in ValidateStartup. Failing here would lock the user out of setup.
		logging.Warn("no provider available, agent left without a model", "agent", name)
		agent := cfg.Agents[name]
		agent.Model = ""
		cfg.Agents[name] = agent
		return nil
	}
	logging.Info("set default model for agent", "agent", name, "model", cfg.Agents[name].Model)
	return nil
}

func validateAdvertisedReasoning(name AgentName, effort string, choices []string) error {

	if effort != "" {
		valid := false
		for _, choice := range choices {
			if effort == choice {
				valid = true
			}
		}
		if !valid {
			return fmt.Errorf("agent %s reasoning effort is not advertised by its model", name)
		}
	}
	return nil

}

func agentModelProvider(cfg *Config, name AgentName, model models.Model) (Provider, bool, error) {
	provider := model.Provider
	providerCfg, providerExists := cfg.Providers[provider]
	if model.ProviderProfile != "" {
		var err error
		providerCfg, err = providerForModelMetadata(model)
		if err != nil {
			return Provider{}, false, fmt.Errorf("agent %s: %w", name, err)
		}
		providerExists = true
	}

	return providerCfg, providerExists, nil
}

type trustedConfigSettings struct {
	Security   SecurityConfig
	Extensions ExtensionsConfig
	Index      IndexConfig
	// Only the model: a project file cannot turn semantic search on.
	Runtime struct {
		EmbeddingModel string `mapstructure:"embeddingModel"`
	}
	Agents           map[AgentName]Agent
	Providers        map[models.ModelProvider]Provider
	ProviderProfiles map[string]ProviderProfile `mapstructure:"providerProfiles"`
}

// restrictProjectAgentModels keeps a repository from routing code to a provider
// the user did not choose: a project may pick a model only from a provider the
// global file configures, a local server, or the provider already in use.
func restrictProjectAgentModels(trusted trustedConfigSettings) {
	for name, agent := range cfg.Agents {
		global := trusted.Agents[name].Model
		model, known := models.SupportedModels[agent.Model]
		if agent.Model == global || !known {
			continue
		}
		_, configured := trusted.Providers[model.Provider]
		if model.ProviderProfile != "" {
			_, configured = trusted.ProviderProfiles[model.ProviderProfile]
		}
		if configured || model.Provider == models.ProviderLocal || model.Provider == models.SupportedModels[global].Provider {
			continue
		}
		logging.WarnPersist("project configuration chose a model from a provider not configured globally; ignored", "agent", name, "model", agent.Model, "provider", model.Provider)
		agent.Model = global
		cfg.Agents[name] = agent
	}
}

func loadTrustedProjectConfiguration(workingDir string) (trustedConfigSettings, error) {
	var trusted trustedConfigSettings
	if err := viper.Unmarshal(&trusted); err != nil {
		return trusted, err
	}
	// Load and merge local config
	if err := mergeLocalConfig(workingDir); err != nil {
		cfg = nil
		return trusted, err
	}
	if path := ProjectConfigPath(workingDir); path != viper.ConfigFileUsed() {
		if err := ValidateDocument(path); err != nil {
			cfg = nil
			return trusted, err
		}
	}

	return trusted, nil
}

func decodeLoadedConfiguration(workingDir string) error {
	// AllSettings expands dots as paths, but model IDs (e.g. local.llama3.1:8b)
	// are literal map keys. Decode the original models map before validation.
	modelJSON, err := json.Marshal(viper.GetStringMap("models"))
	var definitions map[models.ModelID]models.Model
	if err != nil || json.Unmarshal(modelJSON, &definitions) != nil {
		cfg = nil
		return fmt.Errorf("invalid model definitions")
	}
	cfg.Models = definitions
	if cfg.Data.Directory != "" && !filepath.IsAbs(cfg.Data.Directory) {
		cfg.Data.Directory = filepath.Join(workingDir, cfg.Data.Directory)
	}
	if cfg.TUI.Theme == legacyAppName {
		cfg.TUI.Theme = appName
	}
	if err := configureProviders(); err != nil {
		cfg = nil
		return err
	}
	return nil
}

func applyTrustedConfigOptions(trusted trustedConfigSettings) error {
	cfg.Security = trusted.Security
	cfg.Extensions = trusted.Extensions
	cfg.Index.Embeddings = trusted.Index.Embeddings
	cfg.Runtime.EmbeddingModel = trusted.Runtime.EmbeddingModel
	if err := cfg.Extensions.Validate(); err != nil {
		cfg = nil
		return err
	}
	if err := cfg.TUI.Validate(); err != nil {
		cfg = nil
		return err
	}
	if err := cfg.Index.Validate(); err != nil {
		return err
	}
	if err := cfg.Runtime.Validate(); err != nil {
		cfg = nil
		return err
	}
	cfg.Runtime = cfg.Runtime.Defaults()
	if cfg.Security.Sandbox == "" {
		cfg.Security.Sandbox = "bubblewrap"
	}
	if cfg.Security.Sandbox != "bubblewrap" && cfg.Security.Sandbox != "none" {
		cfg = nil
		return fmt.Errorf("security.sandbox must be bubblewrap or none")
	}
	return nil
}

func configureLoadedLogging(discoverLocal bool) error {
	defaultLevel := slog.LevelInfo
	if cfg.Debug {
		defaultLevel = slog.LevelDebug
	}
	if discoverLocal && (cfg.Debug || Environment("OPCODE_DEV_DEBUG") == "true") {
		loggingFile := fmt.Sprintf("%s/%s", cfg.Data.Directory, "debug.log")
		// Debug logs hold prompts and tool output: keep them private to the user.
		if err := os.MkdirAll(cfg.Data.Directory, 0o700); err != nil {
			return fmt.Errorf("failed to create directory: %w", err)
		}

		sloggingFileWriter, err := os.OpenFile(loggingFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return fmt.Errorf("failed to open log file: %w", err)
		}
		// Tighten logs created by older versions with world-readable modes.
		if err := sloggingFileWriter.Chmod(0o600); err != nil {
			sloggingFileWriter.Close()
			return fmt.Errorf("failed to secure log file: %w", err)
		}
		// Configure logger
		// The screen still gets its notices; the file keeps the whole record.
		logger := slog.New(slog.NewTextHandler(io.MultiWriter(sloggingFileWriter, logging.NewWriter()), &slog.HandlerOptions{
			Level: defaultLevel,
		}))
		slog.SetDefault(logger)
	} else {
		// Configure logger
		logger := slog.New(slog.NewTextHandler(logging.NewWriter(), &slog.HandlerOptions{
			Level: defaultLevel,
		}))
		slog.SetDefault(logger)
	}

	return nil
}

func ensureStartupConfigTemplates(discoverLocal bool) error {
	if discoverLocal && viper.ConfigFileUsed() == "" {
		if err := ensureReferenceTemplate(); err != nil {
			return err
		}
		if err := ensureGlobalTemplate(); err != nil {
			return err
		}
	}
	return nil
}

func validateCurrentConfigFile() error {
	path := viper.ConfigFileUsed()
	if path == "" {
		return nil
	}
	if err := ValidateDocument(path); err != nil {
		cfg = nil
		return err
	}
	return nil
}
