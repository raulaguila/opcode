package delegation

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/raulaguila/opcode/internal/format"
	"github.com/raulaguila/opcode/internal/localstate"
	"github.com/stretchr/testify/require"
)

func markCompleted(t *Task) {
	t.Report = &format.Result{Outcome: "completed", SessionID: "session"}
	t.Evidence = t.proof()
}
func TestCancelledCorrectionCannotReuseResult(t *testing.T) {
	d, r := fixture(t)
	task := Task{Status: Status{ID: uuid.NewString(), Project: r.Project, State: "review", Round: 1, Revision: r.Base}, Request: r, Checks: []Check{{Name: "unit", Passed: true}}}
	markCompleted(&task)
	require.True(t, task.verified(d.cfg.Projects[r.Project], task.Revision))
	require.NoError(t, d.save(task))
	d.slots = make(chan struct{}, 1)
	d.slots <- struct{}{}
	_, err := d.continueTask(task.ID, r.Base, "add again", false)
	require.NoError(t, err)
	_, err = d.cancelTask(t.Context(), taskArg{task.ID})
	require.NoError(t, err)
	got := waitTask(t, d, task.ID)
	<-d.slots
	require.Equal(t, "cancelled", got.State)
	require.Nil(t, got.Report)
	var prior Task
	require.NoError(t, localstate.Read(filepath.Join(d.dir(task.ID), "history", "round-01.json"), 4<<20, &prior))
	require.True(t, prior.completed())
	require.Equal(t, "session", got.Session)
	_, err = d.recheck(t.Context(), revisionArg{task.ID, r.Base})
	require.ErrorContains(t, err, "completed implementation")
	require.Error(t, Approve(t.Context(), d.cfg, task.ID, "commit", r.Base))
	got.Report = task.Report
	got.Evidence = task.Evidence
	require.False(t, got.completed())
	var body struct{ Messages []struct{ Content string } }
	require.NoError(t, json.Unmarshal(reviewBody(got, "fixture", "diff"), &body))
	require.Len(t, body.Messages, 2)
	var request reviewInput
	require.NoError(t, json.Unmarshal([]byte(body.Messages[1].Content), &request))
	require.Equal(t, got.contract(), request.roundContract)
	require.Equal(t, "diff", request.Diff)
	require.Contains(t, prompt(got, d.cfg.Projects[r.Project]), "add again")
	markCompleted(&got)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	d.finish(ctx, got, ctx.Err())
	require.False(t, waitTask(t, d, task.ID).completed())
}
