package agent

import (
	"context"
	"encoding/json"
	"fmt"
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

func fileEffectAgent(t *testing.T, approve bool) (*agent, *controlledProvider, string) {
	t.Helper()
	a, p, _, root := runtimeAgent(t, workflow.Execute)
	config.Get().Checks = nil
	config.Get().Data.Directory = t.TempDir()
	config.Get().Security.Sandbox = "none"
	for i := range 9 { // past the 128 MiB hashed in total, so the digest is unavailable
		artifact, err := os.Create(filepath.Join(root, fmt.Sprintf("data-%d.bin", i)))
		require.NoError(t, err)
		require.NoError(t, artifact.Truncate(16<<20))
		require.NoError(t, artifact.Close())
	}
	permissions := permission.NewPermissionService()
	if approve {
		permissions.AutoApproveSession("s")
	}
	a.tools = []tools.BaseTool{tools.SecureTool(tools.NewWriteTool(nil, permissions), permissions), tools.SecureTool(tools.NewEditTool(nil, permissions), permissions), tools.SecureTool(tools.NewPatchTool(nil, permissions), permissions), tools.SecureTool(tools.NewViewTool(nil), permissions), tools.SecureTool(tools.NewBashTool(permissions), permissions)}
	a.tools = append(a.tools, tools.NewValidationTools()...)
	return a, p, root
}

func TestScopedCreateEditAndPatchFinishBesideLargeArtifactWithoutClaimingTests(t *testing.T) {
	a, p, root := fileEffectAgent(t, true)
	done, err := a.Run(context.Background(), "s", "Crie um arquivo de texto")
	require.NoError(t, err)
	call := nextGeneration(t, p)
	replyTools(call, toolCall("request_tools", `{"names":["write","edit","patch","view","get_validation_report"]}`))
	call = nextGeneration(t, p)
	for _, operation := range []message.ToolCall{
		toolCall("write", `{"file_path":"notes.txt","content":"one\n"}`),
		toolCall("view", `{"file_path":"notes.txt"}`),
		toolCall("edit", `{"file_path":"notes.txt","old_string":"one","new_string":"two"}`),
		toolCall("view", `{"file_path":"notes.txt"}`),
		toolCall("patch", `{"patch_text":"*** Begin Patch\n*** Delete File: notes.txt\n*** Add File: final.txt\n+finished\n*** End Patch"}`),
	} {
		replyTools(call, operation)
		call = nextGeneration(t, p)
		result := lastSent(call.history).ToolResults()
		require.Len(t, result, 1)
		require.False(t, result[0].IsError, "%s: %s", operation.Name, result[0].Content)
	}
	replyTools(call, toolCall("get_validation_report", `{}`))
	call = nextGeneration(t, p)
	var report map[string]any
	require.NoError(t, json.Unmarshal([]byte(lastSent(call.history).ToolResults()[0].Content), &report))
	require.Equal(t, true, report["affected_files_verified"])
	require.Equal(t, false, report["file_verification_is_test_validation"])
	require.Empty(t, report["workspace_verification_error"])
	replyTools(call, toolCall("finish_task", `{"status":"completed","summary":"Arquivo salvo e conteúdo verificado; testes não configurados"}`))
	call = nextGeneration(t, p)
	require.False(t, lastSent(call.history).ToolResults()[0].IsError)
	call.reply <- provider.ProviderResponse{Content: "Arquivo salvo e conteúdo verificado. Testes não configurados.", FinishReason: message.FinishReasonEndTurn}
	result := finishGeneration(t, done)
	require.NoError(t, result.Error)
	require.Equal(t, "completed", result.Outcome)
	task, err := a.workflow.Get(context.Background(), "s")
	require.NoError(t, err)
	require.Len(t, task.FileChanges, 2)
	require.Empty(t, task.Validation)
	require.Empty(t, task.Digest, "a file receipt must not become a workspace/test fingerprint")
	raw, err := os.ReadFile(filepath.Join(root, "final.txt"))
	require.NoError(t, err)
	require.Equal(t, "finished", string(raw))
	_, err = os.Stat(filepath.Join(root, "notes.txt"))
	require.ErrorIs(t, err, os.ErrNotExist)
	done, err = a.Run(context.Background(), "s", "Obrigado")
	require.NoError(t, err)
	call = nextGeneration(t, p)
	call.reply <- provider.ProviderResponse{Content: "Disponha.", FinishReason: message.FinishReasonEndTurn}
	require.NoError(t, finishGeneration(t, done).Error, "a new conversational turn must not revalidate a previous write as a new implementation")
	task, err = a.workflow.Get(context.Background(), "s")
	require.NoError(t, err)
	require.Empty(t, task.FileChanges)
	require.False(t, task.Changed)
}

func TestAffectedFileChangedAfterToolCannotComplete(t *testing.T) {
	a, p, root := fileEffectAgent(t, true)
	done, err := a.Run(context.Background(), "s", "Crie um arquivo de texto")
	require.NoError(t, err)
	call := nextGeneration(t, p)
	replyTools(call, toolCall("request_tools", `{"names":["write"]}`))
	call = nextGeneration(t, p)
	replyTools(call, toolCall("write", `{"file_path":"notes.txt","content":"one"}`))
	call = nextGeneration(t, p)
	require.False(t, lastSent(call.history).ToolResults()[0].IsError, "%s", lastSent(call.history).ToolResults()[0].Content)
	path := filepath.Join(root, "notes.txt")
	stamp, err := os.Stat(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("two"), 0600))
	require.NoError(t, os.Chtimes(path, stamp.ModTime(), stamp.ModTime()))
	call.reply <- provider.ProviderResponse{Content: "Arquivo criado.", FinishReason: message.FinishReasonEndTurn}
	require.ErrorContains(t, finishGeneration(t, done).Error, "affected-file verification failed")
	task, err := a.workflow.Get(context.Background(), "s")
	require.NoError(t, err)
	require.Empty(t, task.Validation)
}

func TestScopedCreationWithoutExplicitFinishDoesNotPoisonTheNextTurn(t *testing.T) {
	a, p, _ := fileEffectAgent(t, true)
	done, err := a.Run(context.Background(), "s", "Crie um arquivo de texto")
	require.NoError(t, err)
	call := nextGeneration(t, p)
	replyTools(call, toolCall("request_tools", `{"names":["write"]}`))
	call = nextGeneration(t, p)
	replyTools(call, toolCall("write", `{"file_path":"notes.txt","content":"one"}`))
	call = nextGeneration(t, p)
	require.False(t, lastSent(call.history).ToolResults()[0].IsError)
	call.reply <- provider.ProviderResponse{Content: "Arquivo criado e conteúdo verificado.", FinishReason: message.FinishReasonEndTurn}
	require.NoError(t, finishGeneration(t, done).Error)
	done, err = a.Run(context.Background(), "s", "Obrigado")
	require.NoError(t, err)
	call = nextGeneration(t, p)
	call.reply <- provider.ProviderResponse{Content: "Disponha.", FinishReason: message.FinishReasonEndTurn}
	require.NoError(t, finishGeneration(t, done).Error)
	task, err := a.workflow.Get(context.Background(), "s")
	require.NoError(t, err)
	require.Empty(t, task.FileChanges)
	require.False(t, task.Changed)
}

func TestFileReceiptsDoNotBypassWorkspaceVerificationAfterCommands(t *testing.T) {
	a, p, _ := fileEffectAgent(t, true)
	done, err := a.Run(context.Background(), "s", "Crie um arquivo de texto")
	require.NoError(t, err)
	call := nextGeneration(t, p)
	replyTools(call, toolCall("request_tools", `{"names":["write","bash"]}`))
	call = nextGeneration(t, p)
	replyTools(call, toolCall("write", `{"file_path":"notes.txt","content":"one"}`))
	call = nextGeneration(t, p)
	replyTools(call, toolCall("bash", `{"command":"printf command-ran"}`))
	call = nextGeneration(t, p)
	require.False(t, lastSent(call.history).ToolResults()[0].IsError)
	call.reply <- provider.ProviderResponse{Content: "Arquivo criado.", FinishReason: message.FinishReasonEndTurn}
	require.ErrorContains(t, finishGeneration(t, done).Error, "workspace exceeds validation fingerprint limit")
}

func TestUnavailableVerificationTellsTheModelHowToFinish(t *testing.T) {
	a, p, _ := fileEffectAgent(t, true)
	done, err := a.Run(context.Background(), "s", "Execute os testes")
	require.NoError(t, err)
	call := nextGeneration(t, p)
	replyTools(call, toolCall("request_tools", `{"names":["bash"]}`))
	call = nextGeneration(t, p)
	replyTools(call, toolCall("bash", `{"command":"printf ok"}`))
	call = nextGeneration(t, p)
	replyTools(call, toolCall("finish_task", `{"status":"completed","summary":"ok"}`))
	call = nextGeneration(t, p)
	refused := lastSent(call.history).ToolResults()[0]
	require.True(t, refused.IsError)
	require.Contains(t, refused.Content, "call finish_task with status partial")
	replyTools(call, toolCall("finish_task", `{"status":"partial","summary":"tests ran; workspace not verified"}`))
	call = nextGeneration(t, p)
	require.False(t, lastSent(call.history).ToolResults()[0].IsError)
	call.reply <- provider.ProviderResponse{Content: "Testes executados.", FinishReason: message.FinishReasonEndTurn}
	result := finishGeneration(t, done)
	require.NoError(t, result.Error)
	require.Equal(t, "partial", result.Outcome)
}

func TestFinishedPlanNamesFinishTaskAsTheMissingStep(t *testing.T) {
	g := &generationState{run: &generationRun{mode: workflow.Execute}}
	task := workflow.Task{Objective: "x", Status: "in_progress", Steps: []workflow.Step{{Title: "a", Status: "completed"}}}
	require.Contains(t, g.taskCompletionProblem(task), "finish_task has not succeeded")
	task.Steps[0].Status = "pending"
	require.Contains(t, g.taskCompletionProblem(task), "remains unfinished")
}

func TestVerifiedFilesRemainSeparateWhenConfiguredChecksCannotBeVerified(t *testing.T) {
	a, p, _ := fileEffectAgent(t, true)
	config.Get().Checks = map[string]config.CheckConfig{"test": {Command: "go test ./..."}}
	done, err := a.Run(context.Background(), "s", "Crie um arquivo de texto")
	require.NoError(t, err)
	call := nextGeneration(t, p)
	replyTools(call, toolCall("request_tools", `{"names":["write"]}`))
	call = nextGeneration(t, p)
	replyTools(call, toolCall("write", `{"file_path":"notes.txt","content":"one"}`))
	call = nextGeneration(t, p)
	require.False(t, lastSent(call.history).ToolResults()[0].IsError)
	call.reply <- provider.ProviderResponse{Content: "Arquivo criado; testes pendentes.", FinishReason: message.FinishReasonEndTurn}
	// Giving up with a configured check unverified is sent back once.
	call = nextGeneration(t, p)
	require.Contains(t, lastSent(call.history).Content().String(), "You finished as partial while the configured checks have not passed")
	call.reply <- provider.ProviderResponse{Content: "Ainda não consigo rodar os testes.", FinishReason: message.FinishReasonEndTurn}
	result := finishGeneration(t, done)
	require.NoError(t, result.Error)
	require.Equal(t, "partial", result.Outcome, "the second partial is accepted")
	task, err := a.workflow.Get(context.Background(), "s")
	require.NoError(t, err)
	require.True(t, task.HasFileChanges())
	require.Empty(t, task.Validation)
	require.Contains(t, task.Summary, "affected contents verified")
	require.Contains(t, task.Summary, "check validation unavailable")
	require.NotEmpty(t, task.ValidationProblem(checkCommands()))
}

func TestScopedCreationStillRequiresPermission(t *testing.T) {
	a, p, root := fileEffectAgent(t, false)
	_, err := a.workflow.SetContract(context.Background(), "s", &workflow.Contract{Kind: "change"})
	require.NoError(t, err)
	done, err := a.Run(context.Background(), "s", "Crie um arquivo de texto")
	require.NoError(t, err)
	call := nextGeneration(t, p)
	replyTools(call, toolCall("request_tools", `{"names":["write"]}`))
	call = nextGeneration(t, p)
	replyTools(call, toolCall("write", `{"file_path":"notes.txt","content":"one"}`))
	call = nextGeneration(t, p)
	denied := false
	for _, msg := range call.history {
		for _, result := range msg.ToolResults() {
			denied = denied || result.IsError && result.Content == "Permission denied"
		}
	}
	require.True(t, denied)
	replyTools(call, toolCall("finish_task", `{"status":"partial","summary":"Sem autorização para criar o arquivo"}`))
	call = nextGeneration(t, p)
	call.reply <- provider.ProviderResponse{Content: "Arquivo não criado; autorização negada.", FinishReason: message.FinishReasonEndTurn}
	require.NoError(t, finishGeneration(t, done).Error)
	_, err = os.Stat(filepath.Join(root, "notes.txt"))
	require.ErrorIs(t, err, os.ErrNotExist)
	task, err := a.workflow.Get(context.Background(), "s")
	require.NoError(t, err)
	require.Empty(t, task.FileChanges)
}

// A model that verifies its work but forgets finish_task still leaves the
// task completed: the agent records it through finish_task's own validation.
func TestValidatedWorkWithoutFinishTaskIsRecordedAsCompleted(t *testing.T) {
	a, p, _, _ := runtimeAgent(t, workflow.Execute)
	config.Get().Data.Directory = t.TempDir()
	config.Get().Security.Sandbox = "none"
	config.Get().Checks = map[string]config.CheckConfig{"test": {Command: "printf validated"}}
	permissions := permission.NewPermissionService()
	permissions.AutoApproveSession("s")
	a.tools = []tools.BaseTool{tools.SecureTool(tools.NewWriteTool(nil, permissions), permissions), tools.SecureTool(tools.NewChecksTool(permissions), permissions)}
	done, err := a.Run(context.Background(), "s", "Crie um arquivo de texto")
	require.NoError(t, err)
	replyTools(nextGeneration(t, p), toolCall("request_tools", `{"names":["write","run_checks"]}`))
	replyTools(nextGeneration(t, p), toolCall("write", `{"file_path":"notes.txt","content":"one"}`))
	replyTools(nextGeneration(t, p), toolCall("run_checks", `{"names":["test"]}`))
	last := nextGeneration(t, p)
	last.reply <- provider.ProviderResponse{Content: "Arquivo criado e verificado.", FinishReason: message.FinishReasonEndTurn}
	result := finishGeneration(t, done)
	require.NoError(t, result.Error)
	require.Equal(t, "completed", result.Outcome)
	task, err := a.workflow.Get(context.Background(), "s")
	require.NoError(t, err)
	require.Equal(t, "completed", task.Status)
}
