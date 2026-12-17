package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/raulaguila/opcode/internal/workflow"
	"github.com/stretchr/testify/require"
)

func TestCheckRegressions(t *testing.T) {
	const fail = "--- FAIL: TestX (0.00s)\n    x_test.go:13: wanted 1\nFAIL\tmod\t0.008s"
	const build = "f_test.go:22:5: too many arguments\nFAIL\tmod [build failed]"
	for _, tc := range []struct {
		name, baseline, next string
		regression           bool
	}{
		{"new test", fail, "--- FAIL: TestY (0.01s)", true},
		{"same test", fail, "--- FAIL: TestX (0.02s)", false},
		{"build broke", fail, build, true},
		{"building again", build, fail, false},
		{"shifted line", build, "f_test.go:29:3: too many arguments\nFAIL\tmod [build failed]", false},
		{"new compiler error", build, "a.go:4:5: undefined: foo\n" + build, true},
		{"typescript", "FAIL src/forecast.test.ts > one", "src/forecast.ts(1,3): error TS1005: syntax error", true},
		{"vitest", "\x1b[31m FAIL \x1b[0m src/forecast.test.ts > one", "FAIL src/forecast.test.ts > two", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := checkOutcomes{"test": outcome(tc.baseline, false)}
			require.Equal(t, tc.regression, old.regression(checkOutcomes{"test": outcome(tc.next, false)}) != "")
			require.Empty(t, old.regression(checkOutcomes{"test": outcome("", true)}))
		})
	}
}

func TestCheckReportIncomplete(t *testing.T) {
	for _, raw := range []string{`{}`, `{"checks":[{"name":"test"}]}`, `{"checks":[{"name":"other","metadata":{"exit_code":0}}]}`, `{"checks":[{"name":"test","metadata":{"exit_code":0,"timed_out":true}}]}`, `{"checks":[{"name":"test","metadata":{"exit_code":1,"cancelled":true}}]}`, `{"checks":[{"name":"test","metadata":{"exit_code":-1}}]}`} {
		_, err := readOutcomes(raw, []string{"test"})
		require.Error(t, err)
	}
}

func TestChangeGuardRestoresOnlyRegression(t *testing.T) {
	a, _, _, root := runtimeAgent(t, workflow.Execute)
	config.Get().Security.Sandbox = "none"
	config.Get().Checks = map[string]config.CheckConfig{"test": {Command: "grep -q good source.txt"}}
	path := filepath.Join(root, "source.txt")
	old, accepted, bad := "good", "good + retained", "broken"
	require.NoError(t, os.WriteFile(path, []byte(old), 0600))
	perms := permission.NewPermissionService()
	perms.AutoApproveSession("s")
	check := tools.SecureTool(tools.NewChecksTool(perms), perms)
	contract := &workflow.Contract{Kind: "change", Targets: []string{"source.txt"}, Checks: []string{"test"}}
	r := &generationRun{mode: workflow.Execute, contract: contract, available: []tools.BaseTool{check}, selected: map[string]bool{"run_checks": true}, limits: runtimeConfig()}
	g := generationState{agent: a, ctx: t.Context(), sessionID: "s", run: r}
	require.False(t, r.guarded())
	t.Setenv("OPCODE_DELEGATED_WORKER", "1")
	t.Setenv("OPCODE_DELEGATED_TARGETS", `["source.txt"]`)
	require.NoError(t, g.beginGuard(), "%v", g.history)
	require.True(t, r.guard.reference["test"].passed)
	edit := func(before, after string) {
		ctx := a.toolExecutionContext(g.ctx, "s", "id")
		b := toolBatchExecution{ctx: ctx, run: r}
		require.NoError(t, tools.ApplyFileChanges(b.guardContext(message.ToolCall{Name: "edit"}), []tools.FileChange{{Path: path, Before: &before, After: &after}}))
		require.NotEmpty(t, r.repairNotice())
	}
	verify := func() {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, accepted, string(data))
		require.False(t, r.guard.point.Pending())
	}
	edit(old, accepted)
	require.NoError(t, g.validateBatch())
	require.Empty(t, r.repairNotice())
	verify()
	edit(accepted, bad)
	require.NoError(t, g.validateBatch())
	require.Contains(t, r.repairNotice(), "Rollback")
	require.Contains(t, r.repairNotice(), "source.txt")
	verify()
	require.True(t, g.history[len(g.history)-2].ToolResults()[0].IsError)
	task, err := a.workflow.Get(t.Context(), "s")
	require.NoError(t, err)
	require.Empty(t, task.Validation)
	require.Equal(t, []string{"source.txt"}, verifiedTargets(t.Context(), task))
	edit(accepted, bad)
	ctx, cancel := context.WithCancel(t.Context())
	g.ctx = ctx
	cancel()
	require.NoError(t, g.validateBatch())
	verify()
}

func TestChangeGuardStopsRepeatedCreateWithDifferentPayloads(t *testing.T) {
	a, _, _, root := runtimeAgent(t, workflow.Execute)
	path := filepath.Join(root, "source.txt")
	require.NoError(t, os.WriteFile(path, []byte("original"), 0600))
	t.Setenv("OPCODE_DELEGATED_WORKER", "1")
	t.Setenv("OPCODE_DELEGATED_TARGETS", `["source.txt"]`)
	perms := permission.NewPermissionService()
	perms.AutoApproveSession("s")
	edit := tools.SecureTool(tools.NewEditTool(nil, perms), perms)
	r := &generationRun{mode: workflow.Execute, contract: &workflow.Contract{Kind: "change", Targets: []string{"source.txt"}}, available: []tools.BaseTool{edit}, selected: map[string]bool{"edit": true}, limits: runtimeConfig()}
	g := generationState{agent: a, sessionID: "s", ctx: t.Context(), run: r}
	b := toolBatchExecution{agent: a, sessionID: "s", ctx: a.toolExecutionContext(g.ctx, "s", "id"), run: r}
	for i, payload := range []string{"a", "b", "c", "d"} {
		call := toolCall("edit", `{"file_path":"source.txt","old_string":"","new_string":"`+payload+`"}`)
		result, _, err := b.execute(call)
		require.NoError(t, err)
		require.True(t, result.IsError)
		require.Contains(t, result.Content, "non-empty")
		if i > 0 {
			require.Contains(t, result.Content, "Repeated create rejected")
		}
		err = g.checkRepetition(message.Message{Parts: []message.ContentPart{call}}, &message.Message{Parts: []message.ContentPart{result}})
		if i < 3 {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, "stopped repeated attempts")
			require.False(t, resumable(err))
		}
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "original", string(data))
}

func TestChangeGuardBlocksPrematureCompletion(t *testing.T) {
	a, _, _, _ := runtimeAgent(t, workflow.Execute)
	r := &generationRun{mode: workflow.Execute, contract: &workflow.Contract{Kind: "change"}, guard: &changeGuard{repair: "repair compilation"}}
	_, err := a.workflowFinishTask(r, "s", t.Context(), tools.ToolCall{Input: `{"status":"completed","summary":"done"}`})
	require.ErrorContains(t, err, "repair compilation")
	_, err = a.workflowUpdatePlan(r, "s", t.Context(), tools.ToolCall{Input: `{"objective":"deliver","steps":[{"title":"Implement feature","status":"completed"},{"title":"Check","status":"in_progress"}],"criteria":["works"]}`})
	require.ErrorContains(t, err, "repair compilation")
}

func TestCheckRegressionsVitestStackFrames(t *testing.T) {
	before := outcome("\x1b[31m FAIL \x1b[0m src/lib/sample.test.ts > handles dates\n ❯ src/lib/sample.test.ts:47:54\n ❯ src/lib/service.ts:42:10", false)
	require.False(t, before.build)
	require.Len(t, before.failures, 1)
	now := outcome("FAIL src/lib/sample.test.ts > handles dates\n ❯ src/lib/sample.test.ts:49:51", false)
	require.Empty(t, checkOutcomes{"test": before}.regression(checkOutcomes{"test": now}))
	broken := outcome("src/lib/service.ts:12:2: error TS1005: expected token", false)
	require.True(t, broken.build)
	require.NotEmpty(t, checkOutcomes{"test": before}.regression(checkOutcomes{"test": broken}))
}
