package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/raulaguila/opcode/internal/llm/agent"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/workflow"
	"github.com/stretchr/testify/require"
)

func panelModel(width int) *Model {
	m := New(nil)
	m.width, m.height = width, 30
	m.task = workflow.Task{Steps: []workflow.Step{
		{Title: "Ler", Status: "completed"}, {Title: "Ligar", Status: "in_progress"}, {Title: "Testar", Status: "pending"},
	}, Validation: []workflow.Receipt{{Name: "go vet ./...", Passed: true}, {Name: "go test ./...", Passed: false}}}
	m.queued = []agent.QueuedInstruction{{ID: "q1", Content: "também exporte o total"}}
	m.messages = []message.Message{
		{ID: "a", Role: message.Assistant, Parts: []message.ContentPart{
			message.ToolCall{ID: "e1", Name: "edit", Input: `{"file_path":"/x/report/csv.go"}`, Finished: true},
			message.ToolCall{ID: "e2", Name: "edit", Input: `{"file_path":"/x/report/csv.go"}`, Finished: true},
			message.ToolCall{ID: "e3", Name: "edit", Input: `{"file_path":"/x/handler.go"}`, Finished: true},
		}},
		{ID: "r", Role: message.Tool, Parts: []message.ContentPart{
			message.ToolResult{ToolCallID: "e1", Metadata: `{"additions":10,"removals":1}`},
			message.ToolResult{ToolCallID: "e2", Metadata: `{"additions":4}`},
			message.ToolResult{ToolCallID: "e3", IsError: true, Metadata: `{"additions":99}`},
		}},
	}
	m.version++
	m.layout()
	return m
}

func TestWidePanelShowsPlanChangesChecksAndQueueBesideTheChat(t *testing.T) {
	m := panelModel(140)
	require.True(t, m.panelShown())
	require.Equal(t, 140-panelWidth, m.transcript.Width(), "the chat gives the panel its column")
	screen := ansi.Strip(m.View().Content)
	for _, want := range []string{"PLAN", "check failed", "✓ Ler", "■ Ligar", "○ Testar", "CHANGES", "csv.go", "+14 −1", "✓ go vet ./...", "✗ go test ./...", "QUEUE", "1 também exporte o total"} {
		require.Contains(t, screen, want)
	}
	panel := ansi.Strip(strings.Join(m.panelRows(m.transcript.Height()), "\n"))
	require.NotContains(t, panel, "handler.go", "a failed edit changed nothing")
	require.Contains(t, panel, "1 file")
	require.NotContains(t, screen, "Plan 1/3", "the plan is not also drawn under the chat")
	for i, row := range strings.Split(m.View().Content, "\n") {
		require.Equal(t, m.width, ansi.StringWidth(row), "row %d paints edge to edge", i)
	}
}

func TestNarrowScreenKeepsThePlanUnderTheChat(t *testing.T) {
	m := panelModel(100)
	require.False(t, m.panelShown())
	require.Equal(t, 100, m.transcript.Width())
	screen := ansi.Strip(m.View().Content)
	require.NotContains(t, screen, "CHANGES")
	require.Contains(t, screen, "Plan · 1 of 3 completed")
}

func TestClickInThePanelSelectsNoChatText(t *testing.T) {
	m := panelModel(140)
	require.False(t, m.selectionMouse(tea.MouseClickMsg{X: 130, Y: headerRows + 2, Button: tea.MouseLeft}))
	require.Nil(t, m.selection)
	require.True(t, m.selectionMouse(tea.MouseClickMsg{X: 10, Y: headerRows + 2, Button: tea.MouseLeft}))
}

func TestChecksShowHowLongTheyRanAndWhichAreUnderway(t *testing.T) {
	m := panelModel(140)
	m.task.Validation = []workflow.Receipt{{Name: "go vet ./...", Passed: true, Duration: 800}, {Name: "go test ./...", Passed: true, Duration: 12_400}}
	panel := ansi.Strip(strings.Join(m.panelRows(m.transcript.Height()), "\n"))
	require.Contains(t, panel, "0.8s")
	require.Contains(t, panel, "12s")
	require.Equal(t, "1m5s", shortDuration(65*time.Second))
}

func TestEnterWithAnEmptyComposerOpensTheChangesThePanelLists(t *testing.T) {
	m := panelModel(140)
	m.update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.Equal(t, "No changes in this conversation", m.info, "Enter went to /changes, not to the composer")
	m.info = ""
	m.composer.SetValue("draft")
	m.update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.Empty(t, m.info, "with a draft, Enter sends it")
}

func TestPanelListsOnlyBackgroundProcesses(t *testing.T) {
	m := panelModel(140)
	m.processes = []tools.ProcessSnapshot{
		{ProcessInfo: tools.ProcessInfo{ID: "fg", Command: "go build ./...", Running: true}},
		{ProcessInfo: tools.ProcessInfo{ID: "bg", Command: "npm run dev", Running: true, Background: true}},
	}
	panel := ansi.Strip(strings.Join(m.panelRows(60), "\n"))
	require.Contains(t, panel, "npm run dev")
	require.NotContains(t, panel, "go build", "a bash command shows in the chat, not as a process")
}

func TestClickOnAChangedFileOpensItsDiff(t *testing.T) {
	m := panelModel(140)
	m.View()
	var row int
	for _, hit := range m.panelHits {
		if hit.file != "" {
			row = hit.row
		}
	}
	require.NotZero(t, row)
	m.click(m.chatWidth()+5, headerRows+1+row)
	require.Equal(t, "No changes in this conversation", m.info, "the click went to the changes list")
}

func TestNarrowFooterCountsTheChangedFiles(t *testing.T) {
	m := panelModel(100)
	footer := ansi.Strip(m.footer())
	require.Contains(t, footer, "1 file · queue 1")
	m.click(m.zones.changes[0], m.height-1)
	require.Equal(t, "No changes in this conversation", m.info)
}

func TestHeaderNamesANewConversation(t *testing.T) {
	m := New(nil)
	m.width, m.height = 100, 30
	require.Contains(t, ansi.Strip(m.header()), "conversation new")
	require.NotZero(t, m.zones.title[1], "the slot opens the conversations")
}

// The plan's header says what it waits on: running, a paused run, a proposal.
func TestPanelPlanSaysWhatItWaitsOn(t *testing.T) {
	m := panelModel(140)
	m.task.Validation = nil
	m.busy = true
	panel := ansi.Strip(strings.Join(m.panelRows(30), "\n"))
	require.Contains(t, panel, "1 of 3")
	require.Contains(t, panel, "● Ligar")
	m.busy = false
	panel = ansi.Strip(strings.Join(m.panelRows(30), "\n"))
	require.Contains(t, panel, "paused 1 of 3")
	require.Contains(t, panel, "‖ Ligar")
	m.task.Mode, m.task.Steps = workflow.Plan, []workflow.Step{{Title: "Ler", Status: "pending"}, {Title: "Ligar", Status: "pending"}}
	panel = ansi.Strip(strings.Join(m.panelRows(30), "\n"))
	require.Contains(t, panel, "awaits you")
	require.Contains(t, panel, "2 Ligar")
	for _, line := range strings.Split(panel, "\n") {
		if strings.Contains(line, "Ligar") || strings.Contains(line, "Ler") {
			require.NotContains(t, line, "now", "a proposal has no step under way")
		}
	}
}
