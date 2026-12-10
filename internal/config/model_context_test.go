package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
)

// A model's own context is saved on the model, leaves the chosen model alone,
// survives a restart and 0 hands it back to the provider.
func TestSetModelContextSavesOnTheModelOnly(t *testing.T) {
	isolateModelConfig(t)
	t.Setenv("LOCAL_ENDPOINT", "")
	t.Setenv("OPCODE_TEST_PROVIDER_KEY", "test-key")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	path := filepath.Join(root, "settings.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"providers":{"openai":{"apiKeyEnv":"OPCODE_TEST_PROVIDER_KEY","baseURL":"https://provider.invalid/v1","contextWindow":4096}}}`), 0600))
	viper.SetConfigFile(path)
	loaded, err := Load(root, false)
	require.NoError(t, err)
	chosen := loaded.Agents[AgentCoder].Model
	model := models.Model{ID: "openai.custom-coder", Provider: models.ProviderOpenAI, APIModel: "custom-coder", ContextWindow: 4096, DefaultMaxTokens: 4096}

	require.NoError(t, SetModelContext(model, 32768))
	require.Equal(t, chosen, loaded.Agents[AgentCoder].Model)
	require.EqualValues(t, 32768, ModelWithProviderDefaults(models.SupportedModels[model.ID]).ContextWindow, "the model's value wins over the provider's 4096")
	require.LessOrEqual(t, models.SupportedModels[model.ID].DefaultMaxTokens, int64(16384))

	viper.Reset()
	viper.SetConfigFile(path)
	reloaded, err := Load(root, false)
	require.NoError(t, err)
	require.EqualValues(t, 32768, reloaded.Models[model.ID].ContextWindow)

	require.NoError(t, SetModelContext(model, 0))
	require.True(t, Get().Models[model.ID].UsesAutomaticContext())
	require.EqualValues(t, 4096, ModelWithProviderDefaults(model).ContextWindow, "automatic follows the provider again")
}
