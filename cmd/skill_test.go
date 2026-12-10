package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSkillAndMCPCommandsEditTheUserConfiguration(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	skill := filepath.Join(project, "review")
	require.NoError(t, os.MkdirAll(skill, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: review\ndescription: Review a change\n---\nRead the diff."), 0o600))
	run := func(args ...string) string {
		out, err := rootStartupProcess(t, home, append(args, "--cwd", project)...)
		require.NoError(t, err, out)
		return out
	}

	require.Contains(t, run("skill", "add", skill), "Installed skill review")
	require.FileExists(t, filepath.Join(home, ".local", "share", "opcode", "skills", "review", "SKILL.md"))
	require.Contains(t, run("skill", "list"), "Review a change")
	_, err := rootStartupProcess(t, home, "skill", "add", skill, "--cwd", project)
	require.Error(t, err, "a second copy must not overwrite the first")
	require.Contains(t, run("skill", "remove", "review"), "Removed skill review")
	require.NoDirExists(t, filepath.Join(home, ".local", "share", "opcode", "skills", "review"))

	require.Contains(t, run("mcp", "add", "files", "--env-from", "TOKEN=FILES_TOKEN", "--", "npx", "-y", "server"), "files · MCP stdio")
	require.Contains(t, run("mcp", "add", "remote", "--url", "https://mcp.example.com/mcp", "--header-env", "Authorization=REMOTE_AUTH"), "remote · MCP http")
	list := run("mcp", "list")
	require.Contains(t, list, "npx -y server")
	require.Contains(t, list, "https://mcp.example.com/mcp")
	require.Contains(t, run("mcp", "remove", "files"), "Removed MCP server files")
	raw, err := os.ReadFile(filepath.Join(home, ".opcode", "config.json"))
	require.NoError(t, err)
	require.NotContains(t, string(raw), `"files"`)
	require.Contains(t, string(raw), `"REMOTE_AUTH"`)
}
