package agent

import (
	"context"
	"errors"
	"testing"

	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/raulaguila/opcode/internal/llm/provider"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/stretchr/testify/require"
)

type summaryProbe struct {
	provider.Provider
	sent [][]message.Message
}

func (*summaryProbe) Model() models.Model {
	return models.Model{ID: "summary", Provider: models.ProviderOpenAI, ContextWindow: 128000, DefaultMaxTokens: 1024}
}
func (p *summaryProbe) SendMessages(_ context.Context, history []message.Message, _ []tools.BaseTool) (*provider.ProviderResponse, error) {
	p.sent = append(p.sent, history)
	return &provider.ProviderResponse{Content: "summary text"}, nil
}

type summarySessions struct {
	memorySessions
	summary string
	fail    error
}

func (s *summarySessions) Get(_ context.Context, id string) (session.Session, error) {
	return session.Session{ID: id, SummaryMessageID: s.summary}, nil
}
func (s *summarySessions) SetSummary(_ context.Context, id, summary string) (session.Session, error) {
	if s.fail != nil {
		return session.Session{}, s.fail
	}
	s.summary = summary
	return session.Session{ID: id, SummaryMessageID: summary}, nil
}

func TestSecondSummaryStartsFromTheFirstAndFailuresStop(t *testing.T) {
	a, _, m := steeringAgent(t)
	p, sessions := &summaryProbe{}, &summarySessions{}
	a.summarizeProvider, a.sessions = p, sessions
	ctx := context.Background()
	add := func(text string) {
		_, err := m.Create(ctx, "s", message.CreateMessageParams{Role: message.User, Parts: []message.ContentPart{message.TextContent{Text: text}}})
		require.NoError(t, err)
	}
	add("first")
	add("second")
	a.summarizeSession(ctx, "s", func() {})
	require.NotEmpty(t, sessions.summary)
	add("third")
	a.summarizeSession(ctx, "s", func() {})
	require.Len(t, p.sent, 2)
	require.Len(t, p.sent[1], 3, "the earlier summary, the new message and the prompt; not the whole session")

	events := a.Subscribe(ctx)
	sessions.fail = errors.New("database is locked")
	a.summarizeSession(ctx, "s", func() {})
	failed := false
	for len(events) > 0 {
		event := (<-events).Payload
		require.NotEqual(t, "Summary complete", event.Progress, "a failed save must not report success")
		failed = failed || event.Error != nil
	}
	require.True(t, failed)
}
