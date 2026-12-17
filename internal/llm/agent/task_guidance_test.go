package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/raulaguila/opcode/internal/llm/provider"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/workflow"
	"github.com/stretchr/testify/require"
)

func TestRenameSourceOnlyForExplicitProjectScope(t *testing.T) {
	run := &generationRun{mode: workflow.Execute, selected: map[string]bool{"edit": true}}
	const project = "Renomeie a função calculaTotal para soma em todo o projeto."
	require.Equal(t, "calculaTotal", renameSource(run, project))
	require.Equal(t, "FetchID", renameSource(run, "Rename the method `FetchID` to `LookupID` across the project."))
	for _, question := range []string{
		"Rename FetchID to LookupID in main.go",
		"Rename FetchID to FetchID in all files",
		"Rename .* to LookupID in all files",
		"Do not rename FetchID to LookupID in all files",
		"Rename FetchID to LookupID in all files without searching",
		"Where should I rename FetchID to LookupID in all files?",
	} {
		require.Empty(t, renameSource(run, question), question)
	}
	run.mode = workflow.Plan
	require.Empty(t, renameSource(run, project))
	run.mode = workflow.Execute
	delete(run.selected, "edit")
	require.Empty(t, renameSource(run, project))
}

func TestTaskGuidanceOnlyForRelevantCapabilities(t *testing.T) {
	run := &generationRun{mode: workflow.Ask, selected: map[string]bool{"write": true}}
	require.Contains(t, taskGuidance(run, "Onde está declarada a classe Invoice?"), "path:line")
	require.Contains(t, taskGuidance(run, "Where is Client defined?"), "declaration")
	require.Empty(t, taskGuidance(run, "What calls Client?"))
	const rows = "Write a CSV with IDs 14 through 21, one per line."
	require.Empty(t, taskGuidance(run, rows))
	run.mode = workflow.Execute
	require.Empty(t, taskGuidance(run, rows))
	run.available = []tools.BaseTool{tools.NewWriteTool(nil, nil)}
	require.Contains(t, taskGuidance(run, rows), "sequence_start=14, sequence_end=21")
	require.Contains(t, taskGuidance(run, "Crie uma sequência de -5 até 0, um por linha."), "sequence_start=-5, sequence_end=0")
	for _, question := range []string{
		"Edit lines 14 to 21 of parser.go",
		"Write 1 to 20000, one per line.",
		"Write 5 to 2, one per line.",
		"Write a number per line.",
	} {
		require.Empty(t, taskGuidance(run, question), question)
	}
	run.contract = &workflow.Contract{Kind: "verify"}
	require.Empty(t, taskGuidance(run, rows))
}

func TestPluginGuidanceUsesOriginalObjectiveOnly(t *testing.T) {
	const request = "Work in isolation.\n" + `{"request":{"objective":"Rename getTotal to sum in all files","plan":["use 2 to 8 per row"]},"round":1}` + "\nProject notes: 3 to 5 per line"
	t.Setenv("OPCODE_DELEGATED_WORKER", "")
	require.Equal(t, request, taskObjective(request))
	t.Setenv("OPCODE_DELEGATED_WORKER", "1")
	run := &generationRun{mode: workflow.Execute, selected: map[string]bool{"edit": true, "write": true}, available: []tools.BaseTool{tools.NewWriteTool(nil, nil)}}
	require.Equal(t, "getTotal", renameSource(run, taskObjective(request)))
	require.Empty(t, taskGuidance(run, taskObjective(request)))
	require.Empty(t, taskObjective(`{"request":{"objective":"First goal"},"round":2,"feedback":"Recheck only"}`))
	require.Empty(t, taskObjective("unstructured worker message"))
}

func TestPlanOffersOnlySupportedOutcomes(t *testing.T) {
	a, p, _, _ := runtimeAgent(t, workflow.Plan)
	done, err := a.Run(context.Background(), "s", "Save a plan for updating the API")
	require.NoError(t, err)
	first := nextGeneration(t, p)
	require.Contains(t, toolNames(first), "finish_task")
	for _, tool := range first.exposed {
		info := tool.Info()
		if info.Name == "finish_task" {
			require.Equal(t, []string{"planned", "blocked", "partial"}, info.Parameters["status"].(map[string]any)["enum"])
			require.Contains(t, info.Description, "status planned")
		}
	}
	replyTools(first, toolCall("update_plan", `{"objective":"Update API","steps":[{"title":"Add route","status":"pending"}],"criteria":["Works"],"checks":[]}`), toolCall("finish_task", `{"status":"completed","summary":"Plan ready"}`))
	next := nextGeneration(t, p)
	require.Contains(t, lastSent(next.history).ToolResults()[1].Content, "status planned")
	replyTools(next, toolCall("finish_task", `{"status":"planned","summary":"Plan ready"}`))
	nextGeneration(t, p).reply <- provider.ProviderResponse{Content: "Ready", FinishReason: message.FinishReasonEndTurn}
	require.Equal(t, "planned", finishGeneration(t, done).Outcome)
}

func TestExplicitCallReadsOnlyUnambiguousSource(t *testing.T) {
	const hit = `{"symbol":"discount","path":"shop.py","start_line":2}`
	for _, tc := range []struct {
		name, output string
		reads        int32
	}{
		{"unique", `{"results":[` + hit + `]}`, 1},
		{"more results", `{"more":true,"results":[` + hit + `]}`, 0},
		{"other symbol", `{"results":[{"symbol":"different","path":"shop.py","start_line":2}]}`, 0},
		{"outside", `{"results":[{"symbol":"discount","path":"../shop.py","start_line":2}]}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, p, _, root := runtimeAgent(t, workflow.Ask)
			require.NoError(t, os.WriteFile(filepath.Join(root, "shop.py"), []byte("# Helpers\ndef discount(x):\n    return x - 2\n"), 0600))
			read := &citationReadTool{BaseTool: tools.NewViewTool(nil)}
			a.tools = []tools.BaseTool{read, &countedTool{name: "search_code_index", output: tc.output}}
			done, err := a.Run(context.Background(), "s", "Why does discount(4) return 2?")
			require.NoError(t, err)
			first := nextGeneration(t, p)
			require.Equal(t, tc.reads, read.count.Load())
			if tc.reads > 0 {
				require.Contains(t, lastSent(first.history).ToolResults()[0].Content, "return x - 2")
			}
			first.reply <- provider.ProviderResponse{Content: "Done", FinishReason: message.FinishReasonEndTurn}
			require.NoError(t, finishGeneration(t, done).Error)
		})
	}
	require.Empty(t, explicitCall("Explain discount(5) without reading the project"))
	require.Empty(t, explicitCall("Explain discount(5) and shipping(2)"))
}
