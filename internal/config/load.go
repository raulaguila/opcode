package config

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/raulaguila/opcode/internal/logging"
	"github.com/spf13/viper"
)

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
// mergeLocalConfig merges the project file and returns the agents it names.
func mergeLocalConfig(workingDir string) (map[string]any, error) {
	local := viper.New()
	local.SetConfigFile(ProjectConfigPath(workingDir))
	local.SetConfigType("json")
	if err := local.ReadInConfig(); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to read project configuration: %w", err)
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
	agents, _ := settings["agents"].(map[string]any)
	return agents, viper.MergeConfigMap(settings)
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
	// The agents the project file names: a default picked from the user's
	// credentials at startup is not the project's choice.
	projectAgents map[string]any
}

// restrictProjectAgentModels keeps a repository from routing code to a provider
// the user did not choose: a project may pick a model only from a provider the
// global file configures, a local server, or the provider already in use.
func restrictProjectAgentModels(trusted trustedConfigSettings) {
	for name, agent := range cfg.Agents {
		if _, named := trusted.projectAgents[strings.ToLower(string(name))]; !named {
			continue
		}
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
	// A delegated CLI runs with a private, administrator-defined configuration.
	// Do not let checkout settings override required checks or enable checkpoints.
	if os.Getenv("OPCODE_DELEGATED_WORKER") == "1" {
		return trusted, nil
	}
	// Load and merge local config
	agents, err := mergeLocalConfig(workingDir)
	if err != nil {
		cfg = nil
		return trusted, err
	}
	trusted.projectAgents = agents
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
