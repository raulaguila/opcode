package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/workflow"
	"github.com/stretchr/testify/require"
)

type smallWindowProvider struct{ *controlledProvider }

func (*smallWindowProvider) Model() models.Model { return models.Model{ContextWindow: 16384} }

func TestChangeToolLifetimeAndRepeatedReadPause(t *testing.T) {
	a, p, _, _ := runtimeAgent(t, workflow.Execute)
	run := &generationRun{contract: &workflow.Contract{Kind: "change"}, mode: workflow.Execute, provider: &smallWindowProvider{p}}
	for _, name := range []string{"view", "edit", "run_checks", "ls"} {
		run.available = append(run.available, &countedTool{name: name})
	}
	selectInitialSchemas(run)
	a.prefetchTools(run, "edit")
	run.steps = 12
	names := func() []string { return toolNames(generationCall{exposed: a.exposedTools(run)}) }
	require.ElementsMatch(t, []string{"edit", "run_checks", "view"}, names())
	for _, s := range []string{"a", "b", "a", "b"} {
		result := tools.NewTextResponse(s)
		run.observeChangeTool(toolCall("view", `{"file_path":"`+s+`"}`), &result)
		run.steps++
	}
	require.ElementsMatch(t, []string{"edit", "run_checks"}, names())
	run.steps++
	require.Contains(t, names(), "view")
	run.observeChangeTool(toolCall("edit", "{}"), &tools.ToolResponse{})
	require.Empty(t, run.progress.views)
	run.mode = workflow.Plan
	require.NotContains(t, names(), "edit")
}

func TestChangePlanAndResumeRequireCurrentTargetEvidence(t *testing.T) {
	a, _, _, root := runtimeAgent(t, workflow.Execute)
	ctx := t.Context()
	c := &workflow.Contract{Kind: "change", Targets: []string{"x.go", "y.go"}}
	_, err := a.workflow.SetContract(ctx, "s", c)
	require.NoError(t, err)
	run := &generationRun{mode: workflow.Execute, contract: c}
	g := generationState{agent: a, run: run, ctx: ctx, sessionID: "s"}
	update := func(name string) error {
		_, err := a.workflowUpdatePlan(run, "s", ctx, tools.ToolCall{Input: `{"objective":"Change","steps":[{"title":"Edit ` + name + `","status":"pending"},{"title":"Review","status":"in_progress"}],"criteria":["Works"],"checks":[]}`})
		return err
	}
	require.ErrorContains(t, update("x.go"), "no verified")
	path := filepath.Join(root, "x.go")
	body := "package x"
	require.NoError(t, os.WriteFile(path, []byte(body), 0600))
	require.NoError(t, a.recordFileChanges(ctx, "s", []tools.FileChange{{Path: path, After: &body}}))
	require.ErrorContains(t, update("y.go"), "no current")
	require.NoError(t, update("x.go"))
	run.progress.objective = "Original task"
	run.observeChangeTool(toolCall("run_checks", "{}"), &tools.ToolResponse{IsError: true, Content: "compile error"})
	require.NoError(t, g.resume(os.ErrDeadlineExceeded, 1))
	text := g.history[0].Content().String()
	require.Contains(t, text, `"verified_edits":["x.go"]`)
	require.Contains(t, text, "Original task")
	require.Contains(t, text, "compile error")
	require.NoError(t, os.WriteFile(path, []byte("stale"), 0600))
	require.Contains(t, g.changeReminder(), "No current file edit")
	require.ErrorContains(t, update("y.go"), "no verified")
}

func TestChangeProgressIgnoresStaleRevertedAndOutOfScopeFiles(t *testing.T) {
	_, _, _, root := runtimeAgent(t, workflow.Execute)
	c := &workflow.Contract{Kind: "change", Targets: []string{"target.go"}}
	task := workflow.Task{Contract: c}
	body := "package p"
	for _, name := range []string{"other.go", "target.go"} {
		path := filepath.Join(root, name)
		require.NoError(t, os.WriteFile(path, []byte(body), 0600))
		task.FileChanges = append(task.FileChanges, workflow.FileReceipt{Path: path, After: fileContentHash(&body)})
	}
	task.FileChanges[1].Before = task.FileChanges[1].After
	require.Empty(t, verifiedTargets(t.Context(), task))
	require.NoError(t, checkPlanEvidence(t.Context(), task, []workflow.Step{{Title: "Inspect target.go", Status: "completed"}}))
	require.ErrorContains(t, checkPlanEvidence(t.Context(), task, []workflow.Step{{Title: "Alterar target.go", Status: "completed"}}), "no verified")
	task.FileChanges[1].Before = ""
	require.Equal(t, []string{"target.go"}, verifiedTargets(t.Context(), task))
}

func TestChangeReadGuardAllowsNewContentAndExplicitReads(t *testing.T) {
	run := generationRun{mode: workflow.Execute, contract: &workflow.Contract{Kind: "change"}, steps: 3}
	call := toolCall("view", `{"file_path":"x.go"}`)
	for _, text := range []string{"old", "old", "updated", "updated"} {
		result := tools.NewTextResponse(text)
		run.observeChangeTool(call, &result)
		require.Equal(t, text, result.Content)
	}
	run.requiredCalls = map[string]int{"view": 1}
	run.observeChangeTool(call, &tools.ToolResponse{Content: "updated"})
	require.Zero(t, run.progress.pauseViewAt)
}
