package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRuntimeDefaultsAndInvalidSettings(t *testing.T) {
	defaults := (RuntimeConfig{}).Defaults()
	require.Equal(t, "execute", defaults.Mode)
	require.Zero(t, defaults.MaxSteps, "no step cap by default")
	require.Equal(t, 300, defaults.FirstTokenTimeout)
	require.NoError(t, defaults.Validate())
	for _, value := range []RuntimeConfig{{Mode: "unsafe"}, {MaxSteps: -1}, {MaxSteps: 501}, {MaxSeconds: 86401}, {ToolBudget: 100}, {FirstTokenTimeout: -1}, {IdleTimeout: 601}} {
		require.Error(t, value.Validate())
	}
	require.NoError(t, (RuntimeConfig{Mode: "plan", MaxSteps: 20, MaxSeconds: 600, ToolBudget: 24000, FirstTokenTimeout: 120, IdleTimeout: 30}).Validate())
}
