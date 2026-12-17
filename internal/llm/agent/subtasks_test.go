package agent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/raulaguila/opcode/internal/workflow"
	"github.com/stretchr/testify/require"
)

func TestCycleVisibleRangesAndAlternatingCalls(t *testing.T) {
	var w cycleWatch
	_, _, _, root := runtimeAgent(t, workflow.Execute)
	view := tools.SecureTool(tools.NewViewTool(nil), nil)
	read := func(start, end int, body string) bool {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte(strings.Repeat(body+"\n", 30)), 0600))
		input := fmt.Sprintf(`{"file_path":"a.txt","offset":%d,"limit":%d}`, start-1, end-start+1)
		result, err := view.Run(t.Context(), tools.ToolCall{Input: input})
		require.NoError(t, err)
		require.False(t, result.IsError, result.Content)
		return w.repeated(message.ToolCall{Name: "view"}, message.ToolResult{Content: result.Content, Metadata: result.Metadata})
	}
	require.False(t, read(10, 15, "a"))
	require.False(t, read(16, 25, "a"))
	require.True(t, read(12, 19, "a"))
	require.False(t, read(12, 26, "a"))
	require.False(t, read(12, 26, "b"))
	for i, name := range []string{"grep", "run_checks", "grep", "run_checks", "grep", "run_checks"} {
		id := fmt.Sprint(i)
		value := "same lines"
		if name == "run_checks" {
			value = fmt.Sprintf(`{"checks":[{"name":"test","output":"--- FAIL: TestA (0.02s)","metadata":{"exit_code":1,"start_time":%d}}]}`, i)
		}
		warn, stalled := w.observe([]message.ToolCall{{Name: name, ID: id, Input: id}}, []message.ToolResult{{ToolCallID: id, Content: value}})
		require.Equal(t, i == 3, warn)
		require.Equal(t, i == 5, stalled)
	}
	for i := range 10 {
		warn, stalled := w.observe([]message.ToolCall{{Name: "grep"}, {Name: "grep"}}, []message.ToolResult{{Content: "same lines"}, {Content: fmt.Sprint(i)}})
		require.False(t, warn || stalled)
	}
}

func TestSubtaskContextAfterVerifiedChanges(t *testing.T) {
	a, _, _, root := runtimeAgent(t, workflow.Execute)
	config.Get().Security.Sandbox = "none"
	config.Get().Checks = map[string]config.CheckConfig{"check": {Command: "! grep broken a.txt"}}
	t.Setenv("OPCODE_DELEGATED_WORKER", "1")
	t.Setenv("OPCODE_DELEGATED_TARGETS", `["a.txt","b.txt"]`)
	contract := &workflow.Contract{Kind: "change", Targets: []string{"a.txt", "b.txt"}, Checks: []string{"check"}}
	for _, file := range contract.Targets {
		require.NoError(t, os.WriteFile(filepath.Join(root, file), []byte("original "+file), 0600))
	}
	perms := permission.NewPermissionService()
	perms.AutoApproveSession("s")
	check := tools.SecureTool(tools.NewChecksTool(perms), perms)
	t.Cleanup(func() { _ = check.(interface{ Close() error }).Close() })
	r := &generationRun{mode: workflow.Execute, contract: contract, available: []tools.BaseTool{check, tools.SecureTool(tools.NewViewTool(nil), perms)}, selected: map[string]bool{"run_checks": true, "view": true}, limits: runtimeConfig()}
	g := generationState{agent: a, ctx: t.Context(), sessionID: "s", run: r}
	request, err := a.createUserMessage(g.ctx, "s", "Update a.txt. Update b.txt.", nil)
	require.NoError(t, err)
	r.startMessageID = request.ID
	r.progress.objective = request.Content().Text
	r.startStages()
	g.history = []message.Message{request}
	require.NoError(t, g.beginGuard())
	require.NoError(t, g.beginSubtasks(1))
	require.Equal(t, "a.txt", g.subtasks.current())
	require.NoError(t, g.stageNote("old subtask only"))
	steer, err := a.createUserMessage(g.ctx, "s", "keep the format", nil)
	require.NoError(t, err)
	g.history = append(g.history, steer)
	edit := func(name, old, next string) {
		t.Helper()
		call := message.ToolCall{Name: "edit", ID: "edit"}
		b := toolBatchExecution{ctx: a.toolExecutionContext(g.ctx, "s", "id"), run: r}
		require.NoError(t, tools.ApplyFileChanges(b.guardContext(call), []tools.FileChange{{Path: filepath.Join(root, name), Before: &old, After: &next}}))
		require.NoError(t, g.validateBatch())
		require.NoError(t, g.trackSubtask([]message.ToolCall{call}, []message.ToolResult{{ToolCallID: call.ID}}))
	}
	// Three repeated reads followed by the first compiler/check failure
	// must not immediately abort the repair, even on the last retry.
	g.subtasks.watch.window = 7
	g.subtasks.retries["a.txt"] = 1
	edit("a.txt", "original a.txt", "broken")
	require.Zero(t, g.subtasks.watch.window)
	require.Equal(t, 1, g.subtasks.retries["a.txt"])
	edit("a.txt", "original a.txt", "broken again")
	require.Equal(t, uint8(1), g.subtasks.watch.window)
	require.Len(t, g.subtasks.diagnostics, 1)
	require.Contains(t, r.repairNotice(), "Rollback")
	require.Equal(t, "a.txt", g.subtasks.current())
	require.Len(t, g.subtasks.digests, 1)
	edit("a.txt", "original a.txt", "fixed")
	require.Equal(t, "b.txt", g.subtasks.current())
	require.Len(t, g.subtasks.digests, 2)
	projected := g.providerHistory()
	require.Equal(t, []message.Message{request, steer}, projected[:2])
	require.Len(t, completedToolBatches(projected), 1)
	require.Contains(t, projected[3].ToolResults()[0].Content, "original b.txt")
	require.Contains(t, projected[len(projected)-1].Content().Text, `"verified_edits":["a.txt"]`)
	require.NotContains(t, fmt.Sprint(projected), "old subtask only")
	require.Contains(t, fmt.Sprint(g.history), "old subtask only")
	edit("b.txt", "original b.txt", "second")
	require.Empty(t, g.subtasks.queue)
	require.Contains(t, g.history[len(g.history)-1].Content().Text, "Integration.")
	edit("b.txt", "second", "original b.txt")
	require.Len(t, g.subtasks.digests, 3)
	require.Equal(t, uint8(1), g.subtasks.watch.window)
}

func TestSubtaskCycleBoundSurvivesResumeAndCompaction(t *testing.T) {
	a, _, _, _ := runtimeAgent(t, workflow.Execute)
	r := &generationRun{guard: &changeGuard{}, mode: workflow.Execute, contract: &workflow.Contract{Kind: "change"}, stages: changeStages{targets: []string{"a", "b"}}, steps: 5, toolBytes: 100}
	g := generationState{agent: a, ctx: t.Context(), sessionID: "s", run: r}
	require.NoError(t, g.beginSubtasks(0))
	step := func() error {
		return g.trackSubtask([]message.ToolCall{{Name: "grep"}}, []message.ToolResult{{Content: "same"}})
	}
	for range 3 {
		require.NoError(t, step())
	}
	require.Contains(t, g.history[len(g.history)-1].Content().Text, "Cycle detected")
	require.NoError(t, g.compactAndContinue())
	require.Equal(t, 5, r.steps)
	require.Equal(t, 100, r.toolBytes)
	require.NoError(t, g.resume(errors.New("step limit reached"), 1))
	for range 2 {
		require.NoError(t, step())
	}
	require.Equal(t, "b", g.subtasks.current())
	r.guard.repair = "repair required"
	for range 5 {
		require.NoError(t, step())
	}
	require.Equal(t, "b", g.subtasks.current())
	for range 4 {
		require.NoError(t, step())
	}
	err := step()
	require.ErrorContains(t, err, "stalled tool cycle")
	require.False(t, resumable(err))
}
