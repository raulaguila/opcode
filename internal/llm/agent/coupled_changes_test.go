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

func TestCoupledChangesRealCompiler(t *testing.T) {
	a, _, _, root := runtimeAgent(t, workflow.Execute)
	config.Get().Security.Sandbox = "none"
	config.Get().Checks = map[string]config.CheckConfig{"build": {Command: "go test -vet=off api.go client.go"}}
	t.Setenv("OPCODE_DELEGATED_WORKER", "1")
	t.Setenv("OPCODE_DELEGATED_TARGETS", `["api.go","client.go"]`)
	const api = "package example\nfunc score() int { return 1 }\n"
	const client = "package example\nvar result = score()\n"
	const api2 = "package example\nfunc score(n int) int { return n }\n"
	const client2 = "package example\nvar result = score(2)\n"
	for name, src := range map[string]string{"api.go": api, "client.go": client} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(src), 0600))
	}
	perms := permission.NewPermissionService()
	perms.AutoApproveSession("s")
	check := tools.SecureTool(tools.NewChecksTool(perms), perms)
	t.Cleanup(func() { _ = check.(interface{ Close() error }).Close() })
	contract := &workflow.Contract{Kind: "change", Targets: []string{"api.go", "client.go"}, Checks: []string{"build"}}
	r := &generationRun{mode: workflow.Execute, contract: contract, available: []tools.BaseTool{check}, selected: map[string]bool{"run_checks": true}, limits: runtimeConfig()}
	g := generationState{agent: a, ctx: t.Context(), sessionID: "s", run: r}
	require.NoError(t, g.beginGuard(), "%v", g.history)
	require.True(t, r.guard.reference["build"].passed, "%v", g.history[1].ToolResults())
	edit := func(name, old, next string) {
		t.Helper()
		b := toolBatchExecution{ctx: a.toolExecutionContext(g.ctx, "s", "id"), run: r}
		require.NoError(t, tools.ApplyFileChanges(b.guardContext(message.ToolCall{Name: "edit"}), []tools.FileChange{{Path: filepath.Join(root, name), Before: &old, After: &next}}))
		require.NoError(t, g.validateBatch())
	}
	verify := func(name, content string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, name))
		require.NoError(t, err)
		require.Equal(t, content, string(data))
	}
	// The real compiler rejects the old caller. No plan or final result
	// can claim completion while the definition is pending.
	edit("api.go", api, api2)
	require.Contains(t, r.repairNotice(), "Dependency repair", "%v", g.history)
	require.True(t, r.guard.reference["build"].passed)
	require.Contains(t, g.changeReminder(), "score")
	_, err := a.workflowFinishTask(r, "s", g.ctx, tools.ToolCall{Input: `{"status":"completed"}`})
	require.ErrorContains(t, err, "Dependency repair")
	verify("api.go", api2)
	edit("client.go", client, client2)
	require.Empty(t, r.repairNotice())
	require.False(t, r.guard.point.Pending())
	task, err := a.workflow.Get(g.ctx, "s")
	require.NoError(t, err)
	require.ElementsMatch(t, contract.Targets, verifiedTargets(g.ctx, task))
	require.True(t, task.Validation[0].Passed)
	// Syntax errors trigger full rollback, including the first half.
	edit("api.go", api2, api)
	edit("client.go", client2, "package example\nvar result = )\n")
	require.Contains(t, r.repairNotice(), "Rollback")
	verify("client.go", client2)
	verify("api.go", api2)
	// Repeated reads do not rerun the compiler or reset the turn budget.
	edit("api.go", api2, api)
	checks := r.stages.checks
	for range maxRepairTurns {
		require.NoError(t, g.validateBatch())
	}
	require.Equal(t, checks, r.stages.checks)
	require.False(t, r.guard.point.Pending())
	verify("api.go", api2)
	// Cancellation also restores both sides of a partially migrated call.
	edit("api.go", api2, api)
	edit("client.go", client2, "package example\nvar result = score(3)\n")
	require.True(t, r.guard.point.Pending())
	ctx, cancel := context.WithCancel(t.Context())
	g.ctx = ctx
	cancel()
	require.NoError(t, g.validateBatch())
	verify("api.go", api2)
	verify("client.go", client2)
}

func TestCoupledChangesRequireRecognizedDiagnostics(t *testing.T) {
	before := checkOutcomes{"compile": outcome("", true), "tests": outcome("", true)}
	for _, tc := range []struct {
		name, diagnostic string
		allowed          bool
	}{
		{"missing export", "index.ts(2,3): error TS2305: Module has no exported member", true},
		{"wrong arity", "client.go:3:2: too many arguments in call to score", true},
		{"syntax", "client.go:3:2: syntax error: unexpected }", false},
		{"silent", "", false},
		{"mixed", "client.go:2:2: undefined: score\nclient.go:4:2: syntax error: unexpected token", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := checkOutcomes{"compile": outcome(tc.diagnostic, false), "tests": outcome("", true)}
			require.Equal(t, tc.allowed, len(before.dependencyProblems(next)) > 0)
			next["tests"] = outcome("--- FAIL: TestActualBehavior (0.00s)", false)
			require.Empty(t, before.dependencyProblems(next))
			delete(next, "tests")
			require.Empty(t, before.dependencyProblems(next))
		})
	}
}

func TestCoupledChangesKeepReviewAfterCompaction(t *testing.T) {
	t.Setenv("OPCODE_DELEGATED_WORKER", "1")
	objective, feedback := taskContext("instructions\n" + `{"request":{"objective":"original"},"round":2,"feedback":"Keep valid rows."}` + "\nProject notes")
	require.Empty(t, objective)
	require.Contains(t, feedback, "Keep valid rows.")
	stages := changeStages{targets: []string{"codec/a.go", "codec/b.go"}}
	stages.objectives = stageObjectives(stages.targets, "Use a.go and b.go. Share one rule.")
	require.Contains(t, stages.focus(nil), `"related_targets":["codec/b.go"]`)
}

func TestCoupledCompactOnlyConsecutiveReads(t *testing.T) {
	var history []message.Message
	pair := func(name, id string, failed bool) {
		history = append(history, message.Message{Role: message.Assistant, Parts: []message.ContentPart{message.ToolCall{Name: name, ID: id, Finished: true}}}, message.Message{Role: message.Tool, ID: id, Parts: []message.ContentPart{message.ToolResult{ToolCallID: id, Content: "details " + id, IsError: failed}}})
	}
	pair("grep", "one", false)
	pair("view", "two", false)
	history = append(history, message.Message{Role: message.User, Parts: []message.ContentPart{message.TextContent{Text: "Preserve scope"}}})
	pair("edit", "write", false)
	pair("view", "failed", true)
	pair("view", "three", false)
	pair("search_code_index", "four", false)
	pair("view", "latest", false)
	out, n := compactPriorReads(history)
	require.Equal(t, 8, n)
	require.Len(t, out, 9)
	require.Contains(t, out[0].Content().String(), "one")
	require.Equal(t, history[4:9], out[1:6])
	require.Equal(t, history[13:], out[7:])
	require.Len(t, history[0].ToolCalls(), 1)
	require.Len(t, history, 15)
}
