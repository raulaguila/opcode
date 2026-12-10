package ui

import (
	"github.com/raulaguila/opcode/internal/llm/tools"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/pubsub"
	"github.com/stretchr/testify/require"
)

func TestTranscriptShowsTurnStepsAndOnlyTheLatestReply(t *testing.T) {
	m := New(nil)
	m.width, m.height = 100, 30
	m.messages = []message.Message{
		{ID: "u", Role: message.User, Parts: []message.ContentPart{message.TextContent{Text: "O que faz?"}}},
		{ID: "a1", Role: message.Assistant, Parts: []message.ContentPart{message.ToolCall{ID: "c1", Name: "view", Input: `{"file_path":"/w/README.md"}`, Finished: true}}},
		{ID: "r1", Role: message.Tool, Parts: []message.ContentPart{message.ToolResult{ToolCallID: "c1", Content: "ok"}}},
		{ID: "a2", Role: message.Assistant, Parts: []message.ContentPart{message.ToolCall{ID: "c2", Name: "edit", Input: `{"file_path":"/w/store.go"}`, Finished: true}}},
		{ID: "a3", Role: message.Assistant, Parts: []message.ContentPart{message.TextContent{Text: "FIRST_DRAFT"}}},
		{ID: "a4", Role: message.Assistant, Parts: []message.ContentPart{message.TextContent{Text: "REVISED_REPLY"}}},
	}
	view := ansi.Strip(m.renderTranscript(100))
	require.Contains(t, view, "┃ O que faz?")
	require.Contains(t, view, "│ ✓ read README.md\n  │ ● editing store.go\n  │\n  │ REVISED_REPLY", "the steps and the reply share one bar; a step without a result is still running")
	require.NotContains(t, view, "FIRST_DRAFT", "a revised reply replaces the draft")
	require.Contains(t, view, "REVISED_REPLY")
	m.messages = append(m.messages, message.Message{ID: "r2", Role: message.Tool, Parts: []message.ContentPart{message.ToolResult{ToolCallID: "c2", Content: "no match", IsError: true}}})
	require.Contains(t, ansi.Strip(m.renderTranscript(100)), "✗ edited store.go 1 failure", "failures show and count")
	m.messages = append(m.messages,
		message.Message{ID: "a5", Role: message.Assistant, Parts: []message.ContentPart{message.ToolCall{ID: "c3", Name: "edit", Input: `{"file_path":"/w/store.go"}`, Finished: true}, message.ToolCall{ID: "c4", Name: "edit", Input: `{"file_path":"/w/store.go"}`, Finished: true}}},
		message.Message{ID: "r3", Role: message.Tool, Parts: []message.ContentPart{message.ToolResult{ToolCallID: "c3", IsError: true}, message.ToolResult{ToolCallID: "c4", IsError: true}}})
	require.Contains(t, ansi.Strip(m.renderTranscript(100)), "✗ edited store.go ×2 2 failures", "a repeated target folds into ×N")
}

func TestEmptyScreenAndComposerFollowTheMode(t *testing.T) {
	m := New(nil)
	m.width, m.height = 80, 24
	m.layout()
	require.Contains(t, ansi.Strip(m.renderTranscript(80)), "?")
	for _, mode := range []string{"ask", "plan", "execute"} {
		m.mode = mode
		top := strings.Split(ansi.Strip(m.composerView()), "\n")[0]
		require.True(t, strings.HasPrefix(top, " ▁ "+modeLabel(mode)), top)
	}
	m.cycleMode()
	require.Equal(t, "ask", m.mode, "Shift+Tab wraps from Execute to Ask")
}

func TestDiffPreviewNumbersLinesAndCountsChanges(t *testing.T) {
	diff := "--- a/store.go\n+++ b/store.go\n@@ -44,2 +44,4 @@\n }\n+func Remove() {\n+}\n-old\n"
	rows, added, removed := diffPreview(diff, 40, diffRows)
	require.Equal(t, 2, added)
	require.Equal(t, 1, removed)
	text := ansi.Strip(strings.Join(rows, "\n"))
	require.Contains(t, text, "   44   }")
	require.Contains(t, text, "   45  +func Remove() {")
	require.Contains(t, text, "   45  -old")
}

func TestFooterNamesWhatTheRunIsDoing(t *testing.T) {
	m := New(nil)
	m.messages = []message.Message{
		{ID: "a1", Role: message.Assistant, Parts: []message.ContentPart{message.ToolCall{ID: "c1", Name: "view", Input: `{"file_path":"/w/README.md"}`, Finished: true}}},
		{ID: "r1", Role: message.Tool, Parts: []message.ContentPart{message.ToolResult{ToolCallID: "c1", Content: "ok"}}},
		{ID: "a2", Role: message.Assistant, Parts: []message.ContentPart{message.ToolCall{ID: "c2", Name: "edit", Input: `{"file_path":"/w/main.go"}`, Finished: true}}},
	}
	require.Contains(t, m.doing(), "main.go") // the call without a result is the one running
	require.Equal(t, "+12 −3", sizeLabel(12, 3))
	require.Equal(t, "+12", sizeLabel(12, 0))
	require.Empty(t, sizeLabel(0, 0))
}

func TestTranscriptRepaintsWhenAReplyGrowsButNotWhenTyping(t *testing.T) {
	m := New(nil)
	m.width, m.height = 80, 24
	m.session.ID = "s"
	m.layout()
	reply := message.Message{ID: "a", SessionID: "s", Role: message.Assistant, Parts: []message.ContentPart{message.TextContent{Text: "PRIMEIRA"}}}
	m.Update(pubsub.Event[message.Message]{Type: pubsub.CreatedEvent, Payload: reply})
	require.Contains(t, ansi.Strip(strings.Join(m.rows, "\n")), "PRIMEIRA")
	reply.Parts = []message.ContentPart{message.TextContent{Text: "SEGUNDA"}}
	m.Update(pubsub.Event[message.Message]{Type: pubsub.UpdatedEvent, Payload: reply})
	require.Contains(t, ansi.Strip(strings.Join(m.rows, "\n")), "SEGUNDA")
	painted := m.paintKey
	m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	require.Equal(t, painted, m.paintKey, "typing must not rebuild the transcript")
}

func TestThinkingShowsWhileStreamingAndLeavesOnlyTheAnswer(t *testing.T) {
	m := New(nil)
	m.width, m.height, m.busy = 100, 30, true
	m.messages = []message.Message{
		{ID: "u", Role: message.User, Parts: []message.ContentPart{message.TextContent{Text: "Oi"}}},
		{ID: "a", Role: message.Assistant, Parts: []message.ContentPart{message.ReasoningContent{Thinking: "step one\n2\n3\n4\n5\n6\n7\nPONDERING"}}},
	}
	view := ansi.Strip(m.renderTranscript(100))
	require.Contains(t, view, "PONDERING")
	require.NotContains(t, view, "step one", "only the newest lines of the reasoning show")
	m.messages[1].Parts = append(m.messages[1].Parts, message.TextContent{Text: "ANSWER"}, message.Finish{Reason: message.FinishReasonEndTurn})
	m.busy = false
	view = ansi.Strip(m.renderTranscript(100))
	require.Contains(t, view, "ANSWER")
	require.NotContains(t, view, "PONDERING", "the finished reply shows alone")
}

func TestARunningStepCountsItsSeconds(t *testing.T) {
	m := New(nil)
	m.width, m.height = 100, 30
	asked := time.Now().Unix() - 4
	m.messages = []message.Message{
		{ID: "u", Role: message.User, Parts: []message.ContentPart{message.TextContent{Text: "teste"}}},
		{ID: "a", Role: message.Assistant, Parts: []message.ContentPart{message.ToolCall{ID: "c", Name: "bash", Input: `{"command":"go test ./..."}`, Finished: true}, message.Finish{Reason: message.FinishReasonToolUse, Time: asked}}},
	}
	require.Regexp(t, `● go test \./\.\.\. .*[45]s`, ansi.Strip(m.renderTranscript(100)))
}

func TestTheComposerOffersShiftEnterWhereTheTerminalReportsIt(t *testing.T) {
	m := New(nil)
	m.width, m.height = 100, 30
	require.Contains(t, ansi.Strip(m.composerView()), "Alt+Enter")
	m.update(tea.KeyboardEnhancementsMsg{Flags: 1})
	require.Contains(t, ansi.Strip(m.composerView()), "Shift+Enter")
}

func TestACommandWithoutItsOwnCallShowsInTheTurnItRanIn(t *testing.T) {
	m := New(nil)
	m.width, m.height = 100, 30
	m.messages = []message.Message{
		{ID: "u", Role: message.User, CreatedAt: 100, Parts: []message.ContentPart{message.TextContent{Text: "teste"}}},
		{ID: "a1", Role: message.Assistant, CreatedAt: 101, Parts: []message.ContentPart{message.ToolCall{ID: "c", Name: "run_checks", Input: `{}`, Finished: true}, message.Finish{Reason: message.FinishReasonToolUse, Time: 102}}},
		{ID: "r", Role: message.Tool, CreatedAt: 108, Parts: []message.ContentPart{message.ToolResult{ToolCallID: "c", Content: "ok"}}},
		{ID: "a2", Role: message.Assistant, CreatedAt: 110, Parts: []message.ContentPart{message.TextContent{Text: "FINAL_ANSWER"}, message.Finish{Reason: message.FinishReasonEndTurn, Time: 111}}},
	}
	m.processes = []tools.ProcessSnapshot{{ProcessInfo: tools.ProcessInfo{ID: "p", Command: "go test ./...", StartedAt: time.Unix(103, 0)}}}
	view := ansi.Strip(m.renderTranscript(100))
	require.Less(t, strings.Index(view, "go test ./..."), strings.Index(view, "FINAL_ANSWER"), "the check ran before the answer, so it shows before it")
	require.Equal(t, 1, strings.Count(view, "go test ./..."))

	m.processes = append(m.processes, tools.ProcessSnapshot{ProcessInfo: tools.ProcessInfo{ID: "q", Command: "make lint", Running: true, StartedAt: time.Unix(120, 0)}})
	view = ansi.Strip(m.renderTranscript(100))
	require.Greater(t, strings.Index(view, "make lint"), strings.Index(view, "FINAL_ANSWER"), "one started after the answer follows it")
}

func TestTranscriptKeepsOnlyWhatItDraws(t *testing.T) {
	call := func(id, name string) message.ToolCall {
		return message.ToolCall{ID: id, Name: name, Input: `{"command":"go test"}`, Finished: true}
	}
	messages := shownAll([]message.Message{
		{Role: message.User, Parts: []message.ContentPart{message.TextContent{Text: "veja"}, message.BinaryContent{Path: "a.png", MIMEType: "image/png", Data: make([]byte, 1<<20)}}},
		{Role: message.Assistant, Parts: []message.ContentPart{call("1", "view"), call("2", "bash")}},
		{Role: message.Tool, Parts: []message.ContentPart{
			message.ToolResult{ToolCallID: "1", Content: strings.Repeat("x", 30000), Metadata: `{"additions":1}`},
			message.ToolResult{ToolCallID: "2", Content: "FAIL", IsError: true},
		}},
	})
	require.Nil(t, messages[0].BinaryContent()[0].Data, "image bytes stay in the database")
	results := messages[2].ToolResults()
	require.Empty(t, results[0].Content, "a file read is not drawn")
	require.Equal(t, `{"additions":1}`, results[0].Metadata)
	require.Equal(t, "FAIL", results[1].Content, "command output is drawn")
}
