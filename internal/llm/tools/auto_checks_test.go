package tools

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/stretchr/testify/require"
)

func TestDetectedChecksAreAdoptedOnlyWhenAskedAndNoneConfigured(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o600))
	if config.Get() == nil {
		_, err := config.Load(dir, false)
		require.NoError(t, err)
	}
	cfg := config.Get()
	saved := *cfg
	t.Cleanup(func() { *cfg = saved })
	cfg.Checks, cfg.WorkingDir = nil, dir

	AdoptDetectedChecks(context.Background())
	require.Empty(t, cfg.Checks, "off by default: checks are never configured silently")

	cfg.Runtime.AutoChecks = true
	AdoptDetectedChecks(context.Background())
	require.Equal(t, "go test ./...", cfg.Checks["test"].Command)

	cfg.Checks = map[string]config.CheckConfig{"mine": {Command: "make ci"}}
	AdoptDetectedChecks(context.Background())
	require.Len(t, cfg.Checks, 1, "configured checks win")
}
