package agent

import (
	"context"
	"testing"

	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/workflow"
	"github.com/stretchr/testify/require"
)

func TestDeniedToolStopsRemainingBatch(t *testing.T) {
	a, p, _, _ := runtimeAgent(t, workflow.Ask)
	denied := &hookDenyTool{name: "view"}
	next := &countedTool{name: "ls", output: "must not execute"}
	a.tools = []tools.BaseTool{denied, next}
	done, err := a.Run(context.Background(), "s", "Leia os recursos disponíveis")
	require.NoError(t, err)
	replyTools(nextGeneration(t, p), toolCall("view", `{"file_path":"../notes.txt"}`), toolCall("ls", `{}`))
	result := finishGeneration(t, done)
	require.NoError(t, result.Error)
	require.Equal(t, "blocked", result.Outcome)
	require.Contains(t, result.Message.Content().Text, "../notes.txt")
	require.Equal(t, message.FinishReasonPermissionDenied, result.Message.FinishReason())
	require.EqualValues(t, 1, denied.count.Load())
	require.Zero(t, next.count.Load(), "denial must stop the batch, not only leave the select statement")
}

func TestDenialNoticeRedactsPathsAndOmitsPayloads(t *testing.T) {
	t.Setenv("OPCODE_TEST_SECRET", "private-sentinel")
	notice := denialNotice(message.ToolCall{Name: "write", Input: `{"file_path":"../private-sentinel/test.csv","content":"sensitive body"}`})
	require.Contains(t, notice, "test.csv")
	require.NotContains(t, notice, "private-sentinel")
	require.NotContains(t, notice, "sensitive body")
	other := denialNotice(message.ToolCall{Name: "bash", Input: `{"command":"echo example","path":"example"}`})
	require.NotContains(t, other, "example")
}
