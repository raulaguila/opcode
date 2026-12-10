package cmd

import (
	"bytes"
	"testing"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/stretchr/testify/require"
)

func TestProviderListShowsWhereTheKeyIsNeverTheKey(t *testing.T) {
	cfg := &config.Config{ProviderProfiles: map[string]config.ProviderProfile{
		"inline": {Name: "Inline", Backend: "openai", Provider: config.Provider{APIKey: "sk-secret-value"}},
		"lab":    {Name: "Lab", Backend: "local", Provider: config.Provider{BaseURL: "https://lab/v1", TLSInsecure: true, APIKeyEnv: "LAB_KEY"}},
	}}
	var out bytes.Buffer
	require.NoError(t, listProviders(&out, cfg))
	require.NotContains(t, out.String(), "sk-secret-value")
	require.Contains(t, out.String(), "file")
	require.Contains(t, out.String(), "$LAB_KEY")
	require.Contains(t, out.String(), "INSECURE")
}
