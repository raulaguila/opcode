package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/workflow"
)

// Bootstrap from explicit file and symbol names only.
func (a *agent) bootstrap(ctx context.Context, session, question string, history []message.Message, run *generationRun) ([]message.Message, error) {
	if a.workflow == nil || run.guarded() && len(run.contract.Targets) > 1 && run.progress.objective != "" {
		return history, nil
	}
	view := bootstrapTool(run, tools.ViewToolName)
	if view == nil {
		return history, nil
	}
	return a.bootstrapBasic(ctx, session, question, history, run, view)
}

func (a *agent) bootstrapCall(ctx context.Context, session string, tool tools.BaseTool, input string, history []message.Message, run *generationRun) ([]message.Message, tools.ToolResponse, error) {
	remaining := min(2400, max(0, run.limits.ToolBudget-run.toolBytes))
	if tool.Info().Name == "search_code_index" {
		remaining = min(6000, max(0, run.limits.ToolBudget-run.toolBytes))
	}
	if remaining == 0 {
		return history, tools.NewTextErrorResponse("Context preparation budget exhausted; inspect sources progressively."), nil
	}
	name := tool.Info().Name
	response, reused := reusableSource(ctx, history, name, input)
	// An explicit request to call a tool requires a new actual call, not a cache hit.
	if run.requiredCalls[name] > 0 {
		reused = false
	}
	prefix := "context-"
	if reused {
		prefix = "context-reused-"
	}
	origin := "context"
	if reused {
		origin = "context-reused"
	}
	call := message.ToolCall{ID: fmt.Sprintf("%s%d", prefix, time.Now().UnixNano()), Origin: origin, Name: name, Input: input, Finished: true}
	assistant, err := a.messages.Create(ctx, session, message.CreateMessageParams{Role: message.Assistant, Model: a.Model().ID, Parts: []message.ContentPart{call}})
	if err != nil {
		return history, response, err
	}
	if !reused {
		toolCtx := context.WithValue(ctx, tools.SessionIDContextKey, session)
		toolCtx = context.WithValue(toolCtx, tools.MessageIDContextKey, assistant.ID)
		response, err = tool.Run(toolCtx, tools.ToolCall{ID: call.ID, Name: name, Input: input})
		if err != nil {
			response = tools.NewTextErrorResponse(err.Error())
		}
	}
	response.Content = tools.Clip(response.Content, remaining)
	run.toolBytes += len(response.Content)
	if len(response.Metadata) > min(4096, max(0, run.limits.ToolBudget-run.toolBytes)) {
		response.Metadata = ""
	}
	run.toolBytes += len(response.Metadata)
	a.observePreparation(session, name, reused, len(response.Content)+len(response.Metadata))
	a.finishMessage(ctx, &assistant, message.FinishReasonToolUse)
	result, err := a.messages.Create(ctx, session, message.CreateMessageParams{Role: message.Tool, Parts: []message.ContentPart{message.ToolResult{ToolCallID: call.ID, Name: name, Content: response.Content, Metadata: response.Metadata, IsError: response.IsError}}})
	if err != nil {
		return history, response, err
	}
	return append(history, assistant, result), response, nil
}

// Re-expose a revalidated source only once in the provider projection. Keep all
// tool pairs, inputs, signed state and the persisted transcript intact.
func projectReusedSources(history []message.Message) []message.Message {
	reused := map[string]bool{}
	for _, msg := range history {
		for _, call := range msg.ToolCalls() {
			if call.Origin == "context-reused" {
				reused[call.ID] = true
			}
		}
	}
	latest := map[string]int{}
	for i, msg := range history {
		for _, r := range msg.ToolResults() {
			if reused[r.ToolCallID] && !r.IsError && r.Metadata != "" {
				latest[r.Content+"\x00"+r.Metadata] = i
			}
		}
	}
	result := slices.Clone(history)
	for i, msg := range history {
		result[i] = abbreviateReusedMessage(msg, i, latest)
	}
	return result
}

func reusableSource(ctx context.Context, history []message.Message, name, input string) (tools.ToolResponse, bool) {
	if name != "view" {
		return tools.ToolResponse{}, false
	}
	calls := map[string]message.ToolCall{}
	for _, msg := range history {
		for _, call := range msg.ToolCalls() {
			if call.Name == name && call.Input == input {
				calls[call.ID] = call
			}
		}
	}
	for i := len(history) - 1; i >= 0; i-- {
		for _, result := range history[i].ToolResults() {
			if response, ok := reusableSourceResult(ctx, name, calls, result); ok {
				return response, true
			}
		}
	}
	return tools.ToolResponse{}, false
}

func bootstrapTool(run *generationRun, name string) tools.BaseTool {
	for _, tool := range run.available {
		if tool.Info().Name == name && runAllowsTool(run, tool) && !tools.IsOpaqueTool(tool) {
			return tool
		}
	}
	return nil
}

func (a *agent) bootstrapBasic(ctx context.Context, session, question string, history []message.Message, run *generationRun, view tools.BaseTool) ([]message.Message, error) {
	paths := tools.ProjectContextPaths(question)
	if len(paths) == 0 && run.mode == workflow.Ask && run.selected["search_code_index"] {
		if symbol := explicitCall(question); symbol != "" {
			return a.bootstrapSymbol(ctx, session, symbol, history, run, view)
		}
	}
	for _, path := range paths {
		if run.toolBytes >= run.limits.ToolBudget {
			break
		}
		input, _ := json.Marshal(tools.ViewParams{FilePath: path, Limit: 80})
		next, _, err := a.bootstrapCall(ctx, session, view, string(input), history, run)
		history = next
		if err != nil {
			return history, err
		}
	}
	return a.bootstrapSearch(ctx, session, question, history, run)
}

// Locate a project-wide rename target, or importers of the first named Go package.
func (a *agent) bootstrapSearch(ctx context.Context, session, question string, history []message.Message, run *generationRun) ([]message.Message, error) {
	grep := bootstrapTool(run, tools.GrepToolName)
	if grep == nil || run.toolBytes >= run.limits.ToolBudget {
		return history, nil
	}
	if source := renameSource(run, taskObjective(question)); source != "" {
		input, _ := json.Marshal(tools.GrepParams{Pattern: source, LiteralText: true})
		history, _, err := a.bootstrapCall(ctx, session, grep, string(input), history, run)
		return history, err
	}
	for _, path := range tools.MentionedPaths(question) {
		if pkg := goImportPath(config.WorkingDirectory(), path); pkg != "" {
			input, _ := json.Marshal(tools.GrepParams{Pattern: `"` + pkg + `"`, Include: "*.go", LiteralText: true})
			history, _, err := a.bootstrapCall(ctx, session, grep, string(input), history, run)
			return history, err
		}
	}
	return history, nil
}

// goImportPath is the import path of the package holding a Go file, or "" for
// non-Go files, commands (package main) and workspaces without go.mod.
func goImportPath(root, path string) string {
	if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
		return ""
	}
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return ""
	}
	module := ""
	for line := range strings.SplitSeq(string(mod), "\n") {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			module = strings.Trim(strings.TrimSpace(name), `"`)
			break
		}
	}
	source, err := os.ReadFile(filepath.Join(root, path))
	if module == "" || err != nil {
		return ""
	}
	for line := range strings.SplitSeq(string(source), "\n") {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "package "); ok {
			if strings.TrimSpace(name) == "main" {
				return ""
			}
			break
		}
	}
	if dir := filepath.ToSlash(filepath.Dir(path)); dir != "." {
		return module + "/" + dir
	}
	return module
}

func abbreviateReusedMessage(msg message.Message, index int, latest map[string]int) message.Message {
	result := msg
	i := index

	cloned := false
	for j, part := range msg.Parts {
		r, ok := part.(message.ToolResult)
		if !ok || r.IsError || latest[r.Content+"\x00"+r.Metadata] <= i {
			continue
		}
		if !cloned {
			result.Parts = slices.Clone(result.Parts)
			cloned = true
		}
		r.Content = "[Older source body omitted; this unchanged source was revalidated and supplied again later in this conversation.]"
		r.Metadata = ""
		result.Parts[j] = r
	}

	return result
}

func reusableSourceResult(ctx context.Context, name string, calls map[string]message.ToolCall, result message.ToolResult) (tools.ToolResponse, bool) {
	call, ok := calls[result.ToolCallID]
	if !ok || result.IsError || len(result.Content) > 2400 {
		return tools.ToolResponse{}, false
	}
	r, visible := tools.VisibleSourceReadReceipt(name, result.Content, result.Metadata)
	if visible && normalizedToolPath(r.Path) == normalizedToolPath(toolFilePath(call.Input)) && tools.SourceReadCurrent(ctx, r) {
		return tools.ToolResponse{Content: result.Content, Metadata: result.Metadata}, true
	}
	return tools.ToolResponse{}, false
}

var functionCall = regexp.MustCompile(`\b([a-zA-Z_]\w{1,127})\([^()\n]*\)`)

func explicitCall(question string) string {
	lower := strings.ToLower(question)
	if !hasToolHint(lower, "why ", "por que ", "por quê ", "explique ", "explain ", "how does ", "como funciona ") ||
		hasToolHint(lower, "não leia", "nao leia", "sem ler", "do not read", "don't read", "without reading", "sem consultar", "do not search") {
		return ""
	}
	calls := functionCall.FindAllStringSubmatch(question, 2)
	if len(calls) != 1 {
		return ""
	}
	return calls[0][1]
}

// An index preview locates a function but cannot establish its behavior.
// Read the implementation only when the explicit name resolves unambiguously.
func (a *agent) bootstrapSymbol(ctx context.Context, session, symbol string, history []message.Message, run *generationRun, view tools.BaseTool) ([]message.Message, error) {
	index := bootstrapTool(run, "search_code_index")
	if index == nil {
		return history, nil
	}
	input, _ := json.Marshal(map[string]any{"query": symbol, "intent": "implementation"})
	history, response, err := a.bootstrapCall(ctx, session, index, string(input), history, run)
	if err != nil || response.IsError {
		return history, err
	}
	var page struct {
		More    bool
		Results []struct {
			Path, Symbol string
			Start        int `json:"start_line"`
		}
	}
	if json.Unmarshal([]byte(response.Content), &page) != nil || page.More || len(page.Results) != 1 {
		return history, nil
	}
	hit := page.Results[0]
	if hit.Symbol != symbol || !filepath.IsLocal(hit.Path) || hit.Start < 1 {
		return history, nil
	}
	input, _ = json.Marshal(tools.ViewParams{FilePath: hit.Path, Offset: hit.Start - 1, Limit: 60})
	history, _, err = a.bootstrapCall(ctx, session, view, string(input), history, run)
	return history, err
}
