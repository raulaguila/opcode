package delegation

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/raulaguila/opcode/internal/llm/tools/shell"
	"github.com/stretchr/testify/require"
)

func TestAuditNoMapping(t *testing.T) {
	_, r := fixture(t)
	r.Version = 2
	r.Acceptance = append(r.Acceptance, "independent requirement")
	r.CriterionChecks = map[string][]string{"REQ-001": {"unit"}}
	task := storedTask(r)
	task.Checks = []Check{{Name: "unit", ExitCode: 1}}
	got := task.summary().Criteria
	require.Equal(t, "failed", got[0].Status)
	require.Equal(t, "unverified", got[1].Status)
	require.Empty(t, got[1].Evidence)
}

func TestAuditShutdownAfterImplementation(t *testing.T) {
	d, r := fixture(t)
	p := d.cfg.Projects[r.Project]
	p.MaxRounds = 1
	d.cfg.Projects[r.Project] = p
	task := storedTask(r)
	task.State = "running"
	task.Revision = ""
	require.NoError(t, d.checkout(t.Context(), task))
	require.NoError(t, os.WriteFile(filepath.Join(d.tree(task.ID), "code.txt"), []byte("reviewed\n"), 0600))
	rev, files, err := d.snapshot(t.Context(), task)
	require.NoError(t, err)
	task.Revision, task.Files = rev, files
	markCompleted(&task)
	require.NoError(t, d.checkpoint(&task, "validate"))
	d.stop()
	d.finish(d.ctx, task, d.ctx.Err())
	d.Close()
	next, err := New(t.Context(), d.cfg)
	require.NoError(t, err)
	defer next.Close()
	got, err := next.get(task.ID)
	require.NoError(t, err)
	require.Equal(t, "interrupted", got.State)
	require.True(t, got.completed())
	require.Empty(t, got.Checks)
	_, err = next.resume(t.Context(), revisionArg{task.ID, rev})
	require.NoError(t, err, "resume only checks, without a second coding round")
	if shell.SandboxProblem() == nil {
		done := waitTask(t, next, task.ID)
		require.Equal(t, "review", done.State, done.Error)
		require.Equal(t, 1, done.Round)
		require.Equal(t, rev, done.Revision)
		require.True(t, done.ChecksOnly)
	}
}

func TestAuditRecoverCommitBeforeSave(t *testing.T) {
	t.Run("matching", func(t *testing.T) { recoverCommit(t, false) })
	t.Run("branch changed", func(t *testing.T) { recoverCommit(t, true) })
}

func recoverCommit(t *testing.T, drift bool) {
	d, r := fixture(t)
	task := storedTask(r)
	task.Branch = "opcode/" + task.ID
	task.Revision = ""
	require.NoError(t, d.checkout(t.Context(), task))
	require.NoError(t, os.WriteFile(filepath.Join(d.tree(task.ID), "code.txt"), []byte("reviewed\n"), 0600))
	rev, files, err := d.snapshot(t.Context(), task)
	require.NoError(t, err)
	task.Revision, task.Files = rev, files
	markCompleted(&task)
	require.NoError(t, d.save(task))
	task, err = d.get(task.ID)
	require.NoError(t, err)
	require.NoError(t, d.commitTree(t.Context(), &task))
	// Simulate a shutdown between the Git transaction and persisting task.json.
	d.Close()
	if drift {
		runGit(t, d.cfg.Projects[r.Project].Root, "update-ref", "refs/heads/"+task.Branch, r.Base, task.Commit)
	}
	next, err := New(t.Context(), d.cfg)
	require.NoError(t, err)
	defer next.Close()
	got, err := next.get(task.ID)
	require.NoError(t, err)
	if drift {
		require.Equal(t, "archived", got.State)
		require.Contains(t, got.Error, "manual recovery")
		require.Empty(t, got.Commit)
		return
	}
	require.Equal(t, "committed", got.State)
	require.Equal(t, task.Commit, got.Commit)
	require.NoFileExists(t, next.intentPath(task.ID))
}
