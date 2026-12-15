package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/raulaguila/opcode/internal/llm/agent"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/raulaguila/opcode/internal/pubsub"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/stretchr/testify/require"
)

type promptSessions struct{ session.Service }

func (promptSessions) Create(context.Context, string) (session.Session, error) {
	return session.Session{ID: "non-interactive"}, nil
}

type permissionProbeAgent struct {
	agent.Service
	permissions permission.Service
	directory   string
	allowed     bool
	stop        error
}

func (a *permissionProbeAgent) Run(ctx context.Context, sessionID, _ string, _ ...message.Attachment) (<-chan agent.AgentEvent, error) {
	a.allowed = a.permissions.Request(ctx, permission.CreatePermissionRequest{
		SessionID: sessionID, ToolName: "bash", Action: "execute", Path: a.directory,
	})
	return nil, a.stop
}

func TestNonInteractiveRequiresExplicitAutomaticApproval(t *testing.T) {
	for _, autoApprove := range []bool{false, true} {
		permissions := permission.NewPermissionService()
		probe := &permissionProbeAgent{permissions: permissions, directory: t.TempDir(), stop: errors.New("probe complete")}
		app := &App{Sessions: promptSessions{}, Permissions: permissions, CoderAgent: probe}
		err := app.RunNonInteractive(context.Background(), "test", "text", true, autoApprove)
		require.ErrorIs(t, err, probe.stop)
		require.Equal(t, autoApprove, probe.allowed)
	}
}

type costSessions struct {
	promptSessions
	events chan pubsub.Event[session.Session]
	cost   float64
}

func (s costSessions) Get(_ context.Context, id string) (session.Session, error) {
	return session.Session{ID: id, Cost: s.cost}, nil
}

func (s costSessions) Subscribe(context.Context) <-chan pubsub.Event[session.Session] {
	return s.events
}

type costlyAgent struct {
	agent.Service
	sessions  chan pubsub.Event[session.Session]
	cancelled chan struct{}
}

func (a *costlyAgent) Run(_ context.Context, id, _ string, _ ...message.Attachment) (<-chan agent.AgentEvent, error) {
	done := make(chan agent.AgentEvent, 1)
	go func() {
		a.sessions <- pubsub.Event[session.Session]{Payload: session.Session{ID: id, Cost: 0.75}}
		<-a.cancelled
		close(a.sessions)
		done <- agent.AgentEvent{Error: agent.ErrRequestCancelled}
	}()
	return done, nil
}

func (a *costlyAgent) Cancel(string) { close(a.cancelled) }

type finishedAgent struct{ agent.Service }

func (finishedAgent) Run(context.Context, string, string, ...message.Attachment) (<-chan agent.AgentEvent, error) {
	done := make(chan agent.AgentEvent, 1)
	done <- agent.AgentEvent{Done: true, Outcome: "completed"}
	return done, nil
}

func TestFinalCostCheckedBeforeReportingSuccess(t *testing.T) {
	// No notification is delivered before completion.
	events := make(chan pubsub.Event[session.Session])
	defer close(events)
	for _, cost := range []float64{0.50, 0.75} {
		a := &App{Sessions: costSessions{events: events, cost: cost}, CoderAgent: finishedAgent{}, MaxCost: 0.50}
		err := a.RunNonInteractive(t.Context(), "test", "json", true, false)
		if cost == a.MaxCost {
			require.NoError(t, err)
			continue
		}
		var exit *ExitError
		require.ErrorAs(t, err, &exit)
		require.Equal(t, 3, exit.Code)
	}
}

func TestNonInteractiveStopsAtTheCostLimit(t *testing.T) {
	events := make(chan pubsub.Event[session.Session])
	coder := &costlyAgent{sessions: events, cancelled: make(chan struct{})}
	app := &App{Sessions: costSessions{events: events}, Permissions: permission.NewPermissionService(), CoderAgent: coder, MaxCost: 0.5}
	err := app.RunNonInteractive(context.Background(), "test", "text", true, false)
	var exit *ExitError
	require.ErrorAs(t, err, &exit)
	require.Equal(t, 3, exit.Code)
	require.Contains(t, err.Error(), "cost limit of $0.50")
}

func TestRefusedOperationIsNotReportedAsSuccess(t *testing.T) {
	reply := message.Message{Parts: []message.ContentPart{message.Finish{Reason: message.FinishReasonPermissionDenied}}}
	report := finalReport(agent.AgentEvent{Message: reply, Outcome: "completed"}, "s")
	require.Equal(t, "blocked", report.Outcome)
	require.Contains(t, report.Response, "Permission denied")
}

func TestJSONReportIsPrintedWhenTheRunStopsEarly(t *testing.T) {
	events := make(chan pubsub.Event[session.Session])
	coder := &costlyAgent{sessions: events, cancelled: make(chan struct{})}
	app := &App{Sessions: costSessions{events: events}, Permissions: permission.NewPermissionService(), CoderAgent: coder, MaxCost: 0.5}
	read, write, err := os.Pipe()
	require.NoError(t, err)
	stdout := os.Stdout
	os.Stdout = write
	runErr := app.RunNonInteractive(context.Background(), "test", "json", true, false)
	os.Stdout = stdout
	write.Close()
	raw, _ := io.ReadAll(read)
	require.Error(t, runErr)
	var report map[string]any
	require.NoError(t, json.Unmarshal(raw, &report), string(raw))
	require.Equal(t, "cost_limit", report["outcome"])
	require.Contains(t, report["error"], "cost limit of $0.50")
	require.EqualValues(t, 1, report["version"])
}

type busyAgent struct{ agent.Service }

func (busyAgent) Run(context.Context, string, string, ...message.Attachment) (<-chan agent.AgentEvent, error) {
	return nil, errors.New("session is busy")
}

func TestJSONReportIsPrintedWhenTheRunCannotStart(t *testing.T) {
	app := &App{Sessions: promptSessions{}, Permissions: permission.NewPermissionService(), CoderAgent: busyAgent{}}
	read, write, err := os.Pipe()
	require.NoError(t, err)
	stdout := os.Stdout
	os.Stdout = write
	runErr := app.RunNonInteractive(context.Background(), "test", "json", true, false)
	os.Stdout = stdout
	write.Close()
	raw, _ := io.ReadAll(read)
	require.ErrorContains(t, runErr, "session is busy")
	var report map[string]any
	require.NoError(t, json.Unmarshal(raw, &report), string(raw))
	require.Equal(t, "error", report["outcome"])
	require.Contains(t, report["error"], "session is busy")
	require.EqualValues(t, 1, report["version"])
}
