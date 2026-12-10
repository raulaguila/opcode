package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCheckpointLeavesTheDefaultBranchAndCommitsOnlyTaskFiles(t *testing.T) {
	root := t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_GLOBAL=/dev/null")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.go"), []byte("a"), 0o600))
	run("add", ".")
	run("commit", "-qm", "init")
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.go"), []byte("changed"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "mine.txt"), []byte("user's"), 0o600))
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")

	require.NoError(t, commitCheckpoint(context.Background(), root, "Add CSV export!", "0123456789abcdef", "opcode: Ler", []string{"a.go"}))
	require.Equal(t, "opcode/add-csv-export-01234567", run("branch", "--show-current"))
	require.Equal(t, "opcode: Ler", run("log", "-1", "--format=%s"))
	require.Equal(t, "a.go", run("show", "--name-only", "--format=", "HEAD"))
	require.Contains(t, run("status", "--porcelain"), "mine.txt", "the user's own file stays uncommitted")
	require.Equal(t, "init", run("log", "-1", "--format=%s", "main"))
}
