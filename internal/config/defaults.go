package config

import (
	"os"
	"strings"

	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/spf13/viper"
)

// setProviderDefaults configures LLM provider defaults based on provider provided by
// environment variables and configuration file.
func setProviderDefaults() {
	seedProviderDefaultCredentials()
	// An explicitly selected local endpoint must not pick a remote provider's
	// defaults just because credentials for that provider happen to exist.
	if !viper.GetBool("providers.local.disabled") && (os.Getenv("LOCAL_ENDPOINT") != "" || viper.GetString("providers.local.baseURL") != "") {
		return
	}

	if entry, ok := availableProviderDefault(providerKey); ok {
		viper.SetDefault("agents.coder.model", entry.main)
		viper.SetDefault("agents.summarizer.model", entry.main)
		viper.SetDefault("agents.task.model", entry.task)
		viper.SetDefault("agents.title.model", entry.title)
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
	entry, ok := availableProviderDefault(providerKey)
	if !ok {
		return false
	}
	definition := Agent{Model: entry.main, MaxTokens: 5000}
	switch agent {
	case AgentTitle:
		definition.Model, definition.MaxTokens = entry.title, 80
	case AgentTask:
		definition.Model = entry.task
	}
	if model, known := models.SupportedModels[definition.Model]; known && model.CanReason {
		definition.ReasoningEffort = "medium"
	}
	cfg.Agents[agent] = definition
	return true
}

// providerDefault is the model each agent gets when only a provider's
// credentials are known; the first available entry wins, at startup and when
// a configured model's provider turns out unusable.
type providerDefault struct {
	provider          string      // configuration ID whose key makes it available
	ready             func() bool // availability without a key, when provider is empty
	main, task, title models.ModelID
}

var providerDefaults = []providerDefault{
	{provider: "copilot", main: models.CopilotGPT4o, task: models.CopilotGPT4o, title: models.CopilotGPT4o},
	{provider: "anthropic", main: models.Claude4Sonnet, task: models.Claude4Sonnet, title: models.Claude4Sonnet},
	{provider: "openai", main: models.GPT41, task: models.GPT41Mini, title: models.GPT41Mini},
	{provider: "gemini", main: models.Gemini25, task: models.Gemini25Flash, title: models.Gemini25Flash},
	{provider: "groq", main: models.QWENQwq, task: models.QWENQwq, title: models.QWENQwq},
	{provider: "openrouter", main: models.OpenRouterClaude37Sonnet, task: models.OpenRouterClaude37Sonnet, title: models.OpenRouterClaude35Haiku},
	{provider: "xai", main: models.XAIGrok3Beta, task: models.XAIGrok3Beta, title: models.XAiGrok3MiniFastBeta},
	{ready: hasAWSCredentials, main: models.BedrockClaude37Sonnet, task: models.BedrockClaude37Sonnet, title: models.BedrockClaude37Sonnet},
	{ready: func() bool { return os.Getenv("AZURE_OPENAI_ENDPOINT") != "" }, main: models.AzureGPT41, task: models.AzureGPT41Mini, title: models.AzureGPT41Mini},
	{ready: hasVertexAICredentials, main: models.VertexAIGemini25, task: models.VertexAIGemini25Flash, title: models.VertexAIGemini25Flash},
}

// providerKey resolves a named credential for default selection without
// installing a Viper nested override: an override of providers.<id>.apiKey
// hides sibling fields during Unmarshal. configureProviders resolves the
// actual secret after decode.
func providerKey(id string) string {
	if name := viper.GetString("providers." + id + ".apiKeyEnv"); name != "" {
		return Environment(name)
	}
	return viper.GetString("providers." + id + ".apiKey")
}

func availableProviderDefault(key func(string) string) (providerDefault, bool) {
	for _, entry := range providerDefaults {
		if entry.provider != "" && strings.TrimSpace(key(entry.provider)) != "" || entry.ready != nil && entry.ready() {
			return entry, true
		}
	}
	return providerDefault{}, false
}

// followCoder gives the auxiliary roles the chat's model, unless one was
// chosen for the role (OwnModel). A stored copy of an older chat model is
// not a choice: it follows too, so switching provider never leaves titles,
// summaries or subtasks on the old connection.
func followCoder() {
	coder, ok := cfg.Agents[AgentCoder]
	if !ok || coder.Model == "" {
		return
	}
	for _, name := range []AgentName{AgentTitle, AgentSummarizer, AgentTask} {
		if !cfg.Agents[name].OwnModel {
			cfg.Agents[name] = coder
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
