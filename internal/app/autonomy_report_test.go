package app

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/db"
	"github.com/raulaguila/opcode/internal/format"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/raulaguila/opcode/internal/workflow"
	"github.com/stretchr/testify/require"
)

func TestHeadlessReportCountsResumesCompactionsAndCost(t *testing.T) {
	if config.Get() == nil {
		_, err := config.Load(t.TempDir(), false)
		require.NoError(t, err)
	}
	cfg := config.Get()
	old := *cfg
	t.Cleanup(func() { *cfg = old })
	cfg.Data.Directory = filepath.Join(t.TempDir(), "state")
	conn, err := db.Connect()
	require.NoError(t, err)
	defer conn.Close()
	q := db.New(conn)
	a := &App{Sessions: session.NewService(q), Messages: message.NewService(q)}
	ctx := context.Background()
	sess, err := a.Sessions.Create(ctx, "report")
	require.NoError(t, err)
	_, err = a.Sessions.AddUsage(ctx, sess.ID, 0.42, 10, 5)
	require.NoError(t, err)
	for _, text := range []string{"Automatic resume 1 of 3. The run stopped: x.", "Automatic compaction: the context was full.", "Automatic resume 2 of 3. The run stopped: y."} {
		_, err = a.Messages.Create(ctx, sess.ID, message.CreateMessageParams{Role: message.User, Parts: []message.ContentPart{message.TextContent{Text: text, Origin: "application"}}})
		require.NoError(t, err)
	}
	_, err = a.Messages.Create(ctx, sess.ID, message.CreateMessageParams{Role: message.User, Parts: []message.ContentPart{message.TextContent{Text: "Automatic resume typed by a person"}}})
	require.NoError(t, err)

	var report format.Result
	a.recordAutonomy(ctx, sess.ID, &report)
	require.Equal(t, 2, report.Resumes)
	require.Equal(t, 1, report.Compactions)
	require.InDelta(t, 0.42, report.Cost, 1e-9)
}

func TestReportShowsEachChecksLatestResult(t *testing.T) {
	checks := latestChecks([]workflow.Receipt{{Name: "test", Passed: false}, {Name: "lint", Passed: true}, {Name: "test", Passed: true}})
	require.Equal(t, []format.Check{{Name: "test", Passed: true}, {Name: "lint", Passed: true}}, checks)
}
