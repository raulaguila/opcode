package delegation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/raulaguila/opcode/internal/localstate"
	"github.com/stretchr/testify/require"
)

func TestRetryAndCleanup(t *testing.T) {
	calls := 0
	require.NoError(t, retryMetadata(t.Context(), func() error {
		calls++
		if calls < 2 {
			return errors.New("offline")
		}
		return nil
	}))
	require.Equal(t, 2, calls)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, retryMetadata(ctx, func() error { t.Fatal("called after cancellation"); return nil }), context.Canceled)
	d, r := fixture(t)
	task := storedTask(r)
	task.Revision = ""
	task.State = "cancelled"
	task.Updated = time.Now().Add(-48 * time.Hour)
	require.NoError(t, d.persist(task, true))
	require.NoError(t, d.checkout(t.Context(), task))
	d.Close()
	ids, err := Cleanup(t.Context(), d.cfg, 24*time.Hour, false)
	require.NoError(t, err)
	require.Equal(t, []string{task.ID}, ids)
	file := filepath.Join(d.tree(task.ID), "new")
	require.NoError(t, os.WriteFile(file, []byte("work"), 0600))
	ids, err = Cleanup(t.Context(), d.cfg, 24*time.Hour, true)
	require.NoError(t, err)
	require.Empty(t, ids)
	require.FileExists(t, file)
	require.NoError(t, os.Remove(file))
	ids, err = Cleanup(t.Context(), d.cfg, 24*time.Hour, true)
	require.NoError(t, err)
	require.Len(t, ids, 1)
	require.NoDirExists(t, d.tree(task.ID))
	require.FileExists(t, filepath.Join(d.dir(task.ID), "task.json"))
}

func TestCheckpointFailureAndScope(t *testing.T) {
	d, r := fixture(t)
	p := d.cfg.Projects[r.Project]
	r.Version = 2
	r.CriterionChecks = map[string][]string{"REQ-001": {"unit"}}
	require.NoError(t, r.validate(p))
	task := storedTask(r)
	task.Files = []string{"extra.txt"}
	require.False(t, task.verified(p, r.Base))
	require.Equal(t, []string{"extra.txt"}, task.summary().Unexpected)
	r.Acceptance = append(r.Acceptance, "not text reviewed")
	require.Error(t, r.validate(p))
	r.Acceptance = []string{"aceitar vazio", "Não aceitar vazio"}
	require.Error(t, r.validate(p))
	require.NoError(t, d.save(task))
	require.NoError(t, d.archiveAttempt(task))
	task.Round++
	task.Feedback = "same"
	require.True(t, d.stalled(task, "same"))
	require.NoError(t, d.checkpoint(&task, "validate"))
	var saved record
	require.NoError(t, localstate.Read(filepath.Join(d.dir(task.ID), "task.json"), 4<<20, &saved))
	require.Equal(t, "validate", saved.Step)
	task.Feedback = string(make([]byte, 5<<20))
	require.Error(t, d.checkpoint(&task, "review"))
	require.NoError(t, localstate.Read(filepath.Join(d.dir(task.ID), "task.json"), 4<<20, &saved))
	require.Equal(t, "validate", saved.Step)
}
