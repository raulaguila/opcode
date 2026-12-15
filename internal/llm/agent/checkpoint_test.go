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
	run("add", "mine.txt")
	require.NoError(t, os.WriteFile(filepath.Join(root, "mine.txt"), []byte("newer draft"), 0o600))
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")

	require.NoError(t, commitCheckpoint(context.Background(), root, "Add CSV export!", "0123456789abcdef", "opcode: Ler", []string{"a.go"}))
	require.Equal(t, "opcode/add-csv-export-01234567", run("branch", "--show-current"))
	require.Equal(t, "opcode: Ler", run("log", "-1", "--format=%s"))
	require.Equal(t, "a.go", run("show", "--name-only", "--format=", "HEAD"))
	require.Contains(t, run("status", "--porcelain"), "mine.txt", "the user's own file stays uncommitted")
	require.Equal(t, "user's", run("show", ":mine.txt"))
	require.Equal(t, "AM mine.txt", run("status", "--porcelain"))
	require.Equal(t, "init", run("log", "-1", "--format=%s", "main"))

	checkpoint := func(files ...string) error {
		return commitCheckpoint(t.Context(), root, "next", "session", "next", files)
	}
	require.NoError(t, checkpoint("a.go"))
	require.Equal(t, "opcode: Ler", run("log", "-1", "--format=%s"))
	require.NoError(t, os.Rename(filepath.Join(root, "a.go"), filepath.Join(root, "new.go")))
	require.NoError(t, checkpoint("a.go", "new.go"))
	require.Equal(t, "new.go", run("ls-tree", "--name-only", "HEAD"))
	require.ErrorContains(t, checkpoint("mine.txt"), "clean index")
	require.Equal(t, "user's", run("show", ":mine.txt"))
	require.Equal(t, "AM mine.txt", run("status", "--porcelain"))
}
