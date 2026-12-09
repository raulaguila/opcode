package tools

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/tools/shell"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/stretchr/testify/require"
)

func TestFullAccessIsTheOnlyWayOutOfTheSandbox(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil || shell.AlreadySandboxed() {
		t.Skip("needs bubblewrap outside a sandbox")
	}
	_, err := config.Load(t.TempDir(), false)
	require.NoError(t, err)
	config.Get().Security.Sandbox = "bubblewrap"
	cwd := config.WorkingDirectory()
	confined, err := shell.Command(context.Background(), cwd, "true")
	require.NoError(t, err)
	require.Equal(t, "bwrap", filepath.Base(confined.Path))
	free, err := shell.Command(shell.WithoutSandbox(context.Background()), cwd, "true")
	require.NoError(t, err)
	require.NotEqual(t, "bwrap", filepath.Base(free.Path))
}

// Public registries go through the egress proxy without the flag; asking for
// network means more than that (git or private hosts), so it always asks.
func TestNetworkFlagAlwaysAsksEvenForDeclaredFetch(t *testing.T) {
	skipInsideSandbox(t)
	requireBubblewrap(t)
	dir := gitReadOnlyFixture(t, "bubblewrap")
	gitFixtureCommand(t, dir, "checkout", "--", "tracked.txt")
	permissions := &denyingPermissions{allow: func(permission.CreatePermissionRequest) bool { return true }}
	manager := NewProcessManager()
	defer manager.Close()
	_, err := NewBashTool(permissions, manager).Run(toolContext(), toolInput(BashParams{Command: "go mod download", Network: true}))
	require.NoError(t, err)
	require.Equal(t, "network", permissions.requests[len(permissions.requests)-1].Action)
}
