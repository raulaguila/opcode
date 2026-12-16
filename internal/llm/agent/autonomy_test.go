package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/raulaguila/opcode/internal/llm/provider"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/raulaguila/opcode/internal/workflow"
	"github.com/stretchr/testify/require"
)

// growTool stands for a conversation that outgrew the window: after it runs
// the request no longer fits until the conversation is summarized.
type growTool struct{ a *agent }

func (g *growTool) Info() tools.ToolInfo {
	return tools.ToolInfo{Name: "view", Parameters: map[string]any{}}
}
func (g *growTool) Run(context.Context, tools.ToolCall) (tools.ToolResponse, error) {
	g.a.systemMessage = strings.Repeat("instruction", 30000)
	return tools.NewTextResponse("grown"), nil
}

type shrinkingSummary struct {
	summaryProbe
	a *agent
}

func (s *shrinkingSummary) SendMessages(ctx context.Context, history []message.Message, ts []tools.BaseTool) (*provider.ProviderResponse, error) {
	s.a.systemMessage = ""
	return s.summaryProbe.SendMessages(ctx, history, ts)
}

func TestFullContextIsSummarizedAndTheRunContinues(t *testing.T) {
	a, p, _, _ := runtimeAgent(t, workflow.Execute)
	sessions := &summarySessions{}
	a.summarizeProvider, a.sessions = &shrinkingSummary{a: a}, sessions
	a.tools = []tools.BaseTool{&growTool{a: a}}
	done, err := a.Run(context.Background(), "s", "Investigue")
	require.NoError(t, err)
	replyTools(nextGeneration(t, p), toolCall("view", `{}`))
	next := nextGeneration(t, p)
	require.NotEmpty(t, sessions.summary, "the conversation was summarized")
	require.Equal(t, "summary text", next.history[0].Content().String())
	require.Contains(t, next.history[len(next.history)-1].Content().String(), "Automatic compaction")
	next.reply <- provider.ProviderResponse{Content: "Feito", FinishReason: message.FinishReasonEndTurn}
	require.NoError(t, finishGeneration(t, done).Error)
}

type costedSessions struct {
	memorySessions
	cost float64
}

func (s *costedSessions) Get(_ context.Context, id string) (session.Session, error) {
	return session.Session{ID: id, Cost: s.cost}, nil
}

func TestTurnStopsAtItsCostBudget(t *testing.T) {
	a, p, _, _ := runtimeAgent(t, workflow.Execute)
	config.Get().Runtime.MaxCost = 1
	spend := &costedSessions{cost: 3}
	a.sessions = spend
	a.tools = []tools.BaseTool{&countedTool{name: "view", output: "ok"}}
	done, err := a.Run(context.Background(), "s", "Investigue")
	require.NoError(t, err)
	first := nextGeneration(t, p)
	spend.cost = 4.2 // the first reply cost $1.20, past the $1 budget
	replyTools(first, toolCall("view", `{}`))
	result := finishGeneration(t, done)
	require.ErrorContains(t, result.Error, "cost budget reached ($1.20 of $1.00)")
}

func TestAutomaticLocalContextFitsAQuarterOfMemory(t *testing.T) {
	model := models.Model{ContextAuto: true, ContextWindow: 1 << 20, KVBytesPerToken: 128 << 10}
	capped := capLocalContext(model, 64<<30, "http://127.0.0.1:11434/v1")
	require.EqualValues(t, 131072, capped.ContextWindow, "1M would take 128 GiB of cache")
	require.Contains(t, capped.ContextSource, "quarter of this machine's memory")
	require.EqualValues(t, 1<<20, capLocalContext(model, 64<<30, "http://10.0.0.5:11434").ContextWindow, "a server elsewhere has its own memory")
	model.ContextAuto = false
	require.EqualValues(t, 1<<20, capLocalContext(model, 64<<30, "http://127.0.0.1:11434").ContextWindow, "a chosen context stays")
}

func TestSummaryDropsOldestTurnsWithoutOrphanResults(t *testing.T) {
	history := []message.Message{
		{ID: "ask", Role: message.User},
		{ID: "call", Role: message.Assistant},
		{ID: "result", Role: message.Tool},
		{ID: "reply", Role: message.Assistant},
		{ID: "summarize", Role: message.User},
	}
	p := &auxiliaryPreparedProbe{}
	probe := &agent{maxOutputTokens: 128}
	next, err := fitSuffix(probe, p, history, nil, config.AgentSummarizer)
	require.NoError(t, err)
	require.Equal(t, []string{"ask", "reply", "summarize"}, []string{next[0].ID, next[1].ID, next[2].ID}, "the call's result goes with it")
	require.Len(t, history, 5, "the caller's history is untouched")
}
