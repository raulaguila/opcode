// Package config manages application configuration from various sources.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/raulaguila/opcode/internal/llm/models"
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
	// OwnModel marks an auxiliary role (title, summarizer, task) that runs a
	// model chosen for it; without it the role always runs the chat's model.
	OwnModel bool `json:"ownModel,omitempty"`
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
	ResumeLast  bool  `json:"resumeLast,omitempty"`
	ShowProcess *bool `json:"showProcess,omitempty"`
	// ModelTitles asks the title model to name each new conversation; off,
	// the first message names it and costs no request.
	ModelTitles    bool             `json:"modelTitles,omitempty"`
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

// CheckNames maps each configured check's command to its name, so a running
// check can be told from other processes.
func CheckNames() map[string]string {
	names := map[string]string{}
	if cfg != nil {
		for name, check := range cfg.Checks {
			names[strings.TrimSpace(check.Command)] = name
		}
	}
	return names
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
