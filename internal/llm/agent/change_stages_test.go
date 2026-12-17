package agent

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/provider"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/raulaguila/opcode/internal/workflow"
	"github.com/stretchr/testify/require"
)

func TestDelegatedStagesKeepContractAndBoundChecks(t *testing.T) {
	t.Setenv("OPCODE_DELEGATED_WORKER", "1")
	r := generationRun{mode: workflow.Execute, contract: &workflow.Contract{Kind: "change", Targets: []string{"lib/b.go", "lib/a.go"}}}
	r.progress.objective = "In a.go add parsing. Preserve order. In b.go adjust rendering."
	stage := r.startStages()
	require.Contains(t, stage, "add parsing. Preserve order")
	require.NotContains(t, stage, "rendering")
	require.Equal(t, "lib/b.go", r.contract.Targets[0])
	a := []string{"lib/a.go"}
	require.True(t, r.stages.checkpoint(a, false))
	require.False(t, r.stages.checkpoint(a, false))
	require.Contains(t, r.stages.focus(a), "adjust rendering")
	require.False(t, r.stages.checkpoint(r.contract.Targets, true))
	require.True(t, r.stages.checkpoint(r.contract.Targets, false))
	require.Contains(t, r.stages.focus(r.contract.Targets), "Integration stage")
	r.stages.checks = 4
	require.False(t, r.stages.checkpoint(a, false))
	r.mode = workflow.Ask
	require.Empty(t, r.startStages())
}

func TestIncrementalCheckRunsOnlyConfiguredContractChecks(t *testing.T) {
	a, _, _, root := runtimeAgent(t, workflow.Execute)
	config.Get().Security.Sandbox = "none"
	config.Get().Checks = map[string]config.CheckConfig{"build": {Command: "test -f source.go"}, "other": {Command: "exit 1"}}
	require.NoError(t, os.WriteFile(filepath.Join(root, "source.go"), []byte("package test"), 0600))
	perms := permission.NewPermissionService()
	perms.AutoApproveSession("s")
	check := tools.SecureTool(tools.NewChecksTool(perms), perms)
	r := &generationRun{mode: workflow.Execute, contract: &workflow.Contract{Kind: "change", Checks: []string{"build"}}, available: []tools.BaseTool{check}, selected: map[string]bool{"run_checks": true}, limits: runtimeConfig()}
	g := generationState{agent: a, sessionID: "s", ctx: t.Context(), run: r}
	require.NoError(t, g.incrementalCheck())
	require.Equal(t, "incremental", g.history[0].ToolCalls()[0].Origin)
	task, err := a.workflow.Get(t.Context(), "s")
	require.NoError(t, err)
	require.Len(t, task.Validation, 1, "%v", g.history[1].ToolResults())
	require.True(t, task.Validation[0].Passed)
	require.Equal(t, "build", task.Validation[0].Name)
	r.contract.Checks = []string{"unknown"}
	require.ErrorContains(t, g.incrementalCheck(), "unconfigured")
	require.Equal(t, 1, r.stages.checks)
}

func TestDelegatedTruncatedResponseIsNeverDispatched(t *testing.T) {
	t.Setenv("OPCODE_DELEGATED_WORKER", "1")
	a, p, _, _ := runtimeAgent(t, workflow.Execute)
	c := &workflow.Contract{Kind: "change", Targets: []string{"a.go"}}
	_, err := a.workflow.SetContract(t.Context(), "s", c)
	require.NoError(t, err)
	command := &countedTool{name: "edit"}
	a.tools = []tools.BaseTool{command}
	done, err := a.Run(t.Context(), "s", "Implement the authorized change")
	require.NoError(t, err)
	for i := 0; i < 3; i++ {
		next := nextGeneration(t, p)
		if i > 0 {
			require.Contains(t, lastSent(next.history).Content().String(), "Output recovery")
		}
		next.reply <- provider.ProviderResponse{FinishReason: message.FinishReasonMaxTokens, ToolCalls: []message.ToolCall{toolCall("edit", `{"file_path":"a.go"}`)}}
	}
	require.ErrorIs(t, finishGeneration(t, done).Error, provider.ErrOutputLimit)
	require.Zero(t, command.count.Load())
}

func TestTruncationRecoveryDoesNotRetryToolFailures(t *testing.T) {
	t.Setenv("OPCODE_DELEGATED_WORKER", "1")
	a, _, _, _ := runtimeAgent(t, workflow.Execute)
	g := generationState{agent: a, ctx: t.Context(), sessionID: "s", run: &generationRun{provider: a.provider, mode: workflow.Execute, contract: &workflow.Contract{Kind: "change"}}}
	retry, err := g.recoverStream(message.Message{}, provider.ErrOutputLimit)
	require.False(t, retry)
	require.ErrorIs(t, err, provider.ErrOutputLimit)
	retry, err = g.recoverStream(message.Message{}, errors.Join(errTruncatedGeneration, provider.ErrOutputLimit))
	require.True(t, retry)
	require.NoError(t, err)
	require.Len(t, g.history, 1)
}
