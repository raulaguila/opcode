package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/raulaguila/opcode/internal/logging"
)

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

	followCoder()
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
