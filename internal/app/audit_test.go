package app

import (
	"context"
	"testing"

	"github.com/raulaguila/opcode/internal/llm/agent"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/pubsub"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/stretchr/testify/require"
)

type auditAgent struct {
	finishedAgent
	started bool
}

func (a *auditAgent) Run(ctx context.Context, id, prompt string, attachments ...message.Attachment) (<-chan agent.AgentEvent, error) {
	a.started = true
	return a.finishedAgent.Run(ctx, id, prompt, attachments...)
}

func TestAuditResumeAboveLimit(t *testing.T) {
	events := make(chan pubsub.Event[session.Session])
	defer close(events)
	coder := &auditAgent{}
	a := &App{Sessions: costSessions{events: events, cost: 0.75}, CoderAgent: coder, MaxCost: 0.50, ResumeMode: "plan"}
	err := a.RunNonInteractive(t.Context(), "fixture", "json", true, true, "saved")
	var exit *ExitError
	require.ErrorAs(t, err, &exit)
	require.Equal(t, 3, exit.Code)
	require.False(t, coder.started, "session was over the configured limit before Run")
}
