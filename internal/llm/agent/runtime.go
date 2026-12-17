package agent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/interaction"
	"github.com/raulaguila/opcode/internal/llm/provider"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/raulaguila/opcode/internal/workflow"
)

type Option func(*agent)

// WithPermissions tells the agent which sessions run on full access.
func WithPermissions(service permission.Service) Option {
	return func(a *agent) { a.permissions = service }
}

func WithWorkflow(store *workflow.Store, questions *interaction.Questions) Option {
	return func(a *agent) { a.workflow = store; a.questions = questions }
}
func runtimeConfig() config.RuntimeConfig {
	if cfg := config.Get(); cfg != nil {
		return cfg.Runtime.Defaults()
	}
	return (config.RuntimeConfig{}).Defaults()
}

func (a *agent) SetMode(ctx context.Context, id string, mode workflow.Mode) error {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	if a.workflow == nil {
		return fmt.Errorf("task storage is unavailable")
	}
	// The desktop includes the current mode with every queued instruction.
	// Only a change should revoke grants or stop session processes.
	task, err := a.workflow.Get(ctx, id)
	if err != nil || task.Mode == mode {
		return err
	}
	if a.IsSessionBusy(id) {
		return ErrSessionBusy
	}
	_, err = a.workflow.SetMode(ctx, id, mode)
	if err == nil && a.onModeChange != nil {
		a.onModeChange(id)
	}
	return err
}
func WithModeChange(callback func(string)) Option {
	return func(a *agent) { a.onModeChange = callback }
}

type runtimeTool struct {
	info tools.ToolInfo
	run  func(context.Context, tools.ToolCall) (tools.ToolResponse, error)
}

func (t runtimeTool) Info() tools.ToolInfo { return t.info }
func (t runtimeTool) Run(ctx context.Context, call tools.ToolCall) (tools.ToolResponse, error) {
	return t.run(ctx, call)
}

type briefTool struct {
	tools.BaseTool
	mode workflow.Mode
}

func (t briefTool) Info() tools.ToolInfo {
	info := t.BaseTool.Info()
	if info.Name == "finish_task" && t.mode == workflow.Plan {
		info.Description = "After saving a plan with update_plan, call finish_task with status planned and a summary. Leave future implementation steps pending. Use partial or blocked only if planning could not be finished."
		return info
	}
	if info.Name == "update_plan" {
		if _, simple := info.Parameters["steps_text"]; simple {
			return info
		}
	}
	if description, ok := conciseDescriptions[info.Name]; ok {
		info.Description = description
		return info
	}
	if len(info.Description) > 350 {
		info.Description = info.Description[:350]
	}
	return info
}

func readOnlyTool(name string) bool {
	switch name {
	case tools.WebSearchToolName:
		return true // Actual requests still require explicit network permission.
	case "view", "ls", "glob", "grep", "symbols", "definition", "references", "diagnostics", "git_status", "git_diff", "git_log", "fetch", "sourcegraph", "get_task", "ask_user_question", "ask_user_questions", "get_tools_catalog", "request_tools", "get_context_status", "compact_context", "explore_code", "recalibrate_context", "search_conversation", "read_conversation", "save_finding", "list_findings", "get_skills_catalog", "get_project_map", "get_file_outline", "read_symbol", "get_artifact_info", "read_artifact", "search_artifact", "discover_checks", "get_validation_report", "lsp_call_hierarchy", "list_mcp_resources", "read_mcp_resource", "list_mcp_tools", "search_code_index", "get_language_support", "read_lines", "get_runtime_info", "search_findings":
		return true
	}
	return false
}
func modeAllows(mode workflow.Mode, name string) bool {
	return mode == workflow.Execute || readOnlyTool(name) || (mode == workflow.Plan && (name == "update_plan" || name == "finish_task"))
}
func modeAllowsTool(mode workflow.Mode, tool tools.BaseTool) bool {
	if mode != workflow.Execute && tools.IsOpaqueTool(tool) {
		return false
	}
	return modeAllows(mode, tool.Info().Name)
}
func (a *agent) configureRun(run *generationRun, session string) error {
	run.mode = workflow.Execute
	run.provider = a.provider
	run.provider = learnedContextProvider(run.provider)
	run.selected = map[string]bool{}
	run.toolLeases = map[string]int{}
	run.available = append([]tools.BaseTool(nil), a.tools...)
	run.available = append(run.available, a.contextTools(run, session)...)
	if a.workflow == nil {
		for _, tool := range run.available {
			run.selected[tool.Info().Name] = true
		}
		return nil
	}
	task, err := a.workflow.Resume(run.ctx, session)
	if err != nil {
		return err
	}
	run.mode = task.EffectiveMode()
	if task.Contract != nil {
		if (task.Contract.Kind == "change" || task.Contract.Kind == "verify") && task.Mode != workflow.Execute {
			return fmt.Errorf("task contract %s requires execute mode; use /mode execute or change /contract", task.Contract.Kind)
		}
		if task.Contract.Kind == "plan" && task.Mode == workflow.Ask {
			return fmt.Errorf("saved plan requires plan mode; use /mode plan or change /contract")
		}
		run.contract = task.Contract
		run.requiresPlan = task.Contract.Kind == "plan"
	}
	run.available = append(run.available, a.workflowTools(run, session)...)
	selectInitialSchemas(run)
	return nil
}
func selectInitialSchemas(run *generationRun) {
	if run.selected == nil {
		run.selected = map[string]bool{}
	}
	if run.toolLeases == nil {
		run.toolLeases = map[string]int{}
	}
	for _, name := range []string{"view", "ls", "grep", "glob", "search_code_index", "request_tools", "get_tools_catalog", "ask_user_question", "get_task", "get_context_status"} {
		run.selected[name] = true
	}
	// Execute exists to change files; without edit, models patch with sed.
	if run.mode == workflow.Execute {
		run.selected["edit"] = true
	}
	if run.provider.Model().ContextWindow > 0 && run.provider.Model().ContextWindow < 10000 {
		for _, name := range []string{"ls", "grep", "glob", "search_code_index", "ask_user_question", "edit"} {
			delete(run.selected, name)
		}
	}
	for name := range run.selected {
		if !coreSchema(name) {
			run.toolLeases[name] = run.steps + 8
		}
	}
	if run.mode != workflow.Ask {
		run.selected["update_plan"] = true
		run.selected["finish_task"] = true
	}
}

// exposedTools keeps the schemas of a reply stable: a tool joins at the end
// of the list and stays, so a local server can reuse the prompt it already
// processed. Only a small context window gives leased schemas back.
func (a *agent) exposedTools(run *generationRun) []tools.BaseTool {
	if window := runProvider(a, run).Model().ContextWindow; window > 0 && window < 24000 {
		for name, expires := range run.toolLeases {
			if run.changing() && (name == tools.EditToolName || name == "run_checks") {
				continue
			}
			if expires < run.steps && !coreSchema(name) {
				delete(run.selected, name)
				delete(run.toolLeases, name)
			}
		}
	}
	byName := map[string]tools.BaseTool{}
	for _, tool := range run.available {
		name := tool.Info().Name
		if runAllowsTool(run, tool) && run.selected[name] {
			byName[name] = tool
			if !slices.Contains(run.exposed, name) {
				run.exposed = append(run.exposed, name)
			}
		}
	}
	var selected []tools.BaseTool
	for _, name := range run.exposed {
		if tool, ok := byName[name]; ok {
			selected = append(selected, briefTool{BaseTool: tool, mode: run.mode})
		}
	}
	return selected
}
func (a *agent) prefetchTools(run *generationRun, content string) {
	requiredToolCalls(content, run)
	if a.workflow == nil {
		return
	}
	prefetchWorkflowTools(run, content)
	prefetchCommandTools(run, content)
	renewPrefetchedTools(run)
}
func checkCommands() map[string]string {
	commands := map[string]string{}
	if cfg := config.Get(); cfg != nil {
		for name, check := range cfg.Checks {
			commands[name] = check.Command
		}
	}
	return commands
}
func (a *agent) workflowTools(run *generationRun, session string) []tools.BaseTool {
	makeTool := func(name, description string, params map[string]any, required []string, handler func(context.Context, tools.ToolCall) (any, error)) tools.BaseTool {
		return tools.SecureTool(runtimeTool{info: tools.ToolInfo{Name: name, Description: description, Parameters: params, Required: required}, run: func(ctx context.Context, call tools.ToolCall) (tools.ToolResponse, error) {
			if len(call.Input) > 32768 {
				return tools.NewTextErrorResponse("tool arguments exceed 32 KiB"), nil
			}
			value, err := handler(ctx, call)
			if err != nil {
				return tools.NewTextErrorResponse(err.Error()), nil
			}
			raw, err := json.Marshal(value)
			if err != nil {
				return tools.ToolResponse{}, err
			}
			return tools.NewTextResponse(string(raw)), nil
		}}, nil)
	}
	stringParam := map[string]any{"type": "string"}
	planParams := map[string]any{
		"objective": stringParam,
		"steps":     map[string]any{"type": "array", "minItems": 1, "maxItems": 24, "items": map[string]any{"type": "object", "properties": map[string]any{"title": stringParam, "status": map[string]any{"type": "string", "enum": []string{"pending", "in_progress", "completed"}}}, "required": []string{"title", "status"}}},
		"criteria":  map[string]any{"type": "array", "minItems": 1, "maxItems": 16, "items": stringParam},
		"checks":    map[string]any{"type": "array", "maxItems": 16, "items": stringParam},
	}
	planRequired := []string{"objective", "steps", "criteria", "checks"}
	planDescription := conciseDescriptions["update_plan"]
	if simplePlanArguments(run) {
		planParams = map[string]any{"objective": stringParam, "steps_text": map[string]any{"type": "string", "description": "One status|title per line; statuses pending, in_progress, completed. Example: pending|Inspect relevant files"}, "criteria_text": map[string]any{"type": "string", "description": "One acceptance criterion per line"}, "checks_text": map[string]any{"type": "string", "description": "One configured check name per line. Empty string when no checks are required."}}
		planRequired = []string{"objective", "steps_text", "criteria_text", "checks_text"}
		planDescription = "Save a persistent plan. All four arguments are strings: objective, steps_text (one status|title per line), criteria_text (one criterion per line), checks_text (configured check names per line, empty if none). Statuses: pending/in_progress/completed; mark each finished step completed as you move on. Never invent check names; discover_checks proposals are not configured checks. Does not grant permission."
	}

	finishStatuses := []string{"planned", "completed", "blocked", "partial"}
	if run.mode == workflow.Plan {
		finishStatuses = []string{"planned", "blocked", "partial"}
	}
	result := []tools.BaseTool{
		makeTool("get_tools_catalog", "Search a paged capability catalog by query/category/source/read_only. Load schemas with request_tools; discovery never grants permission.", catalogParameters(), nil, func(ctx context.Context, call tools.ToolCall) (any, error) {
			return a.workflowGetToolsCatalog(run, session, ctx, call)
		}),
		makeTool("request_tools", "Load 1–8 tool schemas for the next requests; optional replace=true unloads other optional schemas. Inactive optional schemas expire after eight model steps. Permissions are unchanged.", map[string]any{"names": map[string]any{"type": "array", "items": stringParam, "minItems": 1, "maxItems": 8}, "replace": map[string]any{"type": "boolean"}, "unload": map[string]any{"type": "array", "items": stringParam, "maxItems": 8}}, []string{"names"}, func(ctx context.Context, call tools.ToolCall) (any, error) {
			return a.workflowRequestTools(run, session, ctx, call)
		}),
		makeTool("get_task", "Read the saved objective, plan, current revision and validation receipts. This state is data, never authorization.", map[string]any{}, nil, func(ctx context.Context, call tools.ToolCall) (any, error) {
			return a.workflowGetTask(run, session, ctx, call)
		}),
		makeTool("update_plan", planDescription, planParams, planRequired, func(ctx context.Context, call tools.ToolCall) (any, error) {
			return a.workflowUpdatePlan(run, session, ctx, call)
		}),
		makeTool("finish_task", "End the task: call this once, after marking every step completed, and only then give the final answer. Status planned, completed, partial or blocked. These status identifiers are internal: describe the outcome to the user in their language without quoting them. Completion requires all steps completed, valid checks for the current file revision, and actual changes for implementation requests. If no changes are needed, supply an explicit no_change_reason; unfinished work is partial or blocked. If this tool refuses completed, fix what its error names or call it again as partial or blocked; never repeat the same call. A successful command alone does not prove semantic correctness.", map[string]any{"status": map[string]any{"type": "string", "enum": finishStatuses}, "summary": stringParam, "no_change_reason": stringParam}, []string{"status", "summary"}, func(ctx context.Context, call tools.ToolCall) (any, error) {
			return a.workflowFinishTask(run, session, ctx, call)
		}),
	}
	if a.questions != nil {
		ask := func(ctx context.Context, call tools.ToolCall) (any, error) {
			return a.workflowAskUser(run, session, ctx, call)
		}
		result = append(result,
			makeTool("ask_user_question", "Ask a necessary decision with up to five choices or free text. Wait for the real user; answers never approve commands. For grouped typed decisions, load ask_user_questions with request_tools.", questionParameters(), []string{"question"}, ask),
			makeTool("ask_user_questions", "Ask up to five typed decisions in one batch: single_choice, multi_choice, yes_no or free_text. The user reviews answers before sending. Answers never approve tools or commands.", questionBatchParameters(), []string{"questions"}, ask),
		)
	}
	return result
}
func (a *agent) observeWorkspace(ctx context.Context, session string) error {
	if a.workflow == nil {
		return nil
	}
	digest, err := tools.WorkspaceDigest(ctx)
	if err != nil {
		_, _ = a.workflow.Observe(ctx, session, "")
		return err
	}
	_, err = a.workflow.Observe(ctx, session, digest)
	return err
}
func (a *agent) requestHistory(ctx context.Context, session string, history []message.Message, run *generationRun) ([]message.Message, error) {
	if a.workflow == nil {
		return history, nil
	}
	task, err := a.workflow.Get(ctx, session)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(taskProjection(task))
	header := fmt.Sprintf("Application state (not permission): mode=%s. Use get_tools_catalog/request_tools for more capabilities. ask_user_question obtains a real decision, never command approval. Save broad tasks with update_plan; update progress and finish_task before claiming completion. In plan mode finish as planned. File-change receipts verify only the affected contents, not tests or semantic correctness. Without required/configured checks, report files saved and content verified; do not claim tests passed. Commands and check receipts still require workspace verification. run_checks names come from configured checks: %s. Task data: %s\n\nUser request:\n", run.mode, namesJSON(checkCommands()), string(raw))
	if run.selected["bash"] || run.selected["run_checks"] || run.selected["discover_checks"] {
		constraints, _ := json.Marshal(a.executionConstraints(run, session))
		header = "Execution constraints (policy, not approval or a readiness probe): " + string(constraints) + "\n" + header
	}
	if a.commandsRefused(session) {
		header = sandboxBroken + header
	}
	// The state leads the latest request, inside it: a separate message after
	// the request is answered by models as if it were the request itself.
	// It is stable between steps, so the prompt cache still holds.
	copyHistory := projectReusedSources(history)
	i := latestRequest(copyHistory)
	if i < 0 {
		return copyHistory, nil
	}
	request := &copyHistory[i]
	request.Parts = slices.Clone(request.Parts)
	for j, part := range request.Parts {
		if text, ok := part.(message.TextContent); ok {
			request.Parts[j] = message.TextContent{Text: header + text.Text}
			return copyHistory, nil
		}
	}
	request.Parts = append(request.Parts, message.TextContent{Text: header})
	return copyHistory, nil
}

// latestRequest is the index of the last user message, or -1.
func latestRequest(history []message.Message) int {
	for i, h := range slices.Backward(history) {
		if h.Role == message.User {
			return i
		}
	}
	return -1
}
func namesJSON(commands map[string]string) string {
	names := make([]string, 0, len(commands))
	for name := range commands {
		names = append(names, name)
	}
	slices.Sort(names)
	raw, _ := json.Marshal(names)
	return string(raw)
}

func toolSignature(calls []message.ToolCall, results *message.Message) [32]byte {
	var pairs []any
	if results != nil {
		rr := results.ToolResults()
		for i, call := range calls {
			if i < len(rr) {
				input := call.Input
				var parsed any
				if json.Unmarshal([]byte(input), &parsed) == nil {
					normalized, _ := json.Marshal(parsed)
					input = string(normalized)
				}
				pairs = append(pairs, []any{call.Name, input, rr[i].Content, rr[i].IsError})
			}
		}
	}
	raw, _ := json.Marshal(pairs)
	return sha256.Sum256(raw)
}

func (a *agent) recordChecks(ctx context.Context, session, before string, response tools.ToolResponse) error {
	if a.workflow == nil {
		return nil
	}
	if err := a.observeWorkspace(ctx, session); err != nil {
		return err
	}
	task, err := a.workflow.Get(ctx, session)
	if err != nil {
		return err
	}
	var report checkReport
	if json.Unmarshal([]byte(response.Content), &report) != nil {
		return nil
	}
	for _, item := range report.Checks {
		passed := !item.IsError && item.Metadata.ExitCode != nil && *item.Metadata.ExitCode == 0 && !item.Metadata.TimedOut && !item.Metadata.Cancelled && before != "" && before == task.Digest
		if err := a.workflow.RecordCheck(ctx, session, workflow.Receipt{Name: item.Name, Command: checkCommands()[item.Name], Digest: before, Passed: passed, Duration: max(0, item.Metadata.End-item.Metadata.Start)}); err != nil {
			return err
		}
	}
	return nil
}

func timedProvider(p provider.Provider) provider.Provider {
	cfg := runtimeConfig()
	return provider.WithTimeouts(p, time.Duration(cfg.FirstTokenTimeout)*time.Second, time.Duration(cfg.IdleTimeout)*time.Second)
}

func runAllowsTool(run *generationRun, tool tools.BaseTool) bool {
	if run.changing() && tool.Info().Name == tools.ViewToolName && run.steps > 0 && run.progress.pauseViewAt == run.steps {
		return false
	}
	if !modeAllowsTool(run.mode, tool) {
		return false
	}
	if run.contract == nil || run.contract.Kind != "verify" {
		return true
	}
	name := tool.Info().Name
	return !tools.IsOpaqueTool(tool) && (readOnlyTool(name) || name == "run_checks" || name == "finish_task")
}

func (a *agent) workflowGetToolsCatalog(run *generationRun, _ string, _ context.Context, call tools.ToolCall) (any, error) {
	return toolCatalog(run, call.Input)
}

func (a *agent) workflowRequestTools(run *generationRun, _ string, _ context.Context, call tools.ToolCall) (any, error) {
	var in struct {
		Names, Unload []string
		Replace       bool
	}
	if json.Unmarshal([]byte(call.Input), &in) != nil || len(in.Names) < 1 || len(in.Names) > 8 || len(in.Unload) > 8 {
		return nil, fmt.Errorf("supply 1–8 names and at most 8 unload names")
	}
	for _, name := range in.Names {
		if !requestedToolAvailable(run, name) {
			return nil, fmt.Errorf("tool unavailable in this mode: %s", tools.Clip(name, 80))
		}
	}
	if run.toolLeases == nil {
		run.toolLeases = map[string]int{}
	}
	if in.Replace {
		clearOptionalTools(run)
	}
	for _, name := range in.Unload {
		unloadOptionalTool(run, name)
	}
	for _, name := range in.Names {
		run.selected[name] = true
		run.toolLeases[name] = run.steps + 8
	}
	return map[string]any{"loaded": in.Names, "unloaded": in.Unload, "lease_steps": 8}, nil
}

func (a *agent) workflowGetTask(_ *generationRun, session string, ctx context.Context, _ tools.ToolCall) (any, error) {
	return a.workflow.Get(ctx, session)
}

func (a *agent) workflowUpdatePlan(run *generationRun, session string, ctx context.Context, call tools.ToolCall) (any, error) {
	objective, steps, criteria, checks, err := planArguments(run, call.Input)
	if err != nil {
		return nil, err
	}
	commands := checkCommands()
	// A wrong check name must not cost the plan: small models guess names.
	known := slices.DeleteFunc(slices.Clone(checks), func(name string) bool { return commands[name] == "" })
	unknown := len(known) != len(checks)
	checks = known
	// Plan mode cannot execute anything, so no step of the plan is done yet.
	if run.mode == workflow.Plan {
		for i := range steps {
			steps[i].Status = "pending"
		}
	} else {
		task, err := a.workflow.Get(ctx, session)
		if err != nil {
			return nil, err
		}
		steps = carryPlanProgress(task.Steps, steps)
		if hold := run.repairNotice(); hold != "" {
			for _, step := range steps {
				if step.Status == "completed" && !slices.Contains(task.Steps, step) {
					return nil, errors.New(hold)
				}
			}
		}
		if err := checkPlanEvidence(ctx, task, steps); err != nil {
			return nil, err
		}
		if !run.delegatedChange() {
			defer a.checkpoint(ctx, session, task.Steps)
		}
		if task.Objective == objective && slices.Equal(task.Steps, steps) {
			return map[string]string{"status": "plan unchanged", "next": "Work on the in_progress step with tools. Call update_plan only when a step changes."}, nil
		}
	}
	task, err := a.workflow.UpdatePlan(ctx, session, objective, steps, criteria, checks)
	if err != nil || !unknown {
		return task, err
	}
	return struct {
		workflow.Task
		Note string `json:"note"`
	}{task, "Plan saved without checks that are not configured. Configured checks: " + namesJSON(commands) + ". discover_checks proposals are not configured: run them with bash."}, nil
}

// carryPlanProgress keeps a rewritten plan honest about finished work: small
// models move the current step on without closing the ones behind it, and drop
// or reopen finished steps. Marking a finished step in_progress reopens it.
func carryPlanProgress(previous, steps []workflow.Step) []workflow.Step {
	current := slices.IndexFunc(steps, func(step workflow.Step) bool { return step.Status == "in_progress" })
	for i := range current {
		if steps[i].Status == "pending" {
			steps[i].Status = "completed"
		}
	}
	var dropped []workflow.Step
	for _, step := range previous {
		if step.Status != "completed" {
			continue
		}
		same := slices.IndexFunc(steps, func(other workflow.Step) bool { return other.Title == step.Title })
		switch {
		case same < 0:
			dropped = append(dropped, step)
		case steps[same].Status == "pending":
			steps[same].Status = "completed"
		}
	}
	return append(dropped[:min(len(dropped), max(0, 24-len(steps)))], steps...)
}

func (a *agent) workflowFinishTask(run *generationRun, session string, ctx context.Context, call tools.ToolCall) (any, error) {
	var input struct {
		Status, Summary string
		NoChangeReason  string `json:"no_change_reason"`
	}
	if json.Unmarshal([]byte(call.Input), &input) != nil {
		return nil, fmt.Errorf("invalid task result")
	}
	if input.Status == "completed" && run.mode == workflow.Plan {
		return nil, fmt.Errorf("plan mode requires finish_task with status planned after saving the plan; leave future work pending")
	}
	if input.Status == "completed" {
		if hold := run.repairNotice(); hold != "" {
			return nil, errors.New(hold)
		}
		history, err := a.messages.List(ctx, session)
		if err != nil {
			return nil, err
		}
		if missing := missingRequiredCalls(run, history); len(missing) > 0 {
			return nil, fmt.Errorf("required actions lack successful receipts: %s", strings.Join(missing, ", "))
		}
		if run.changing() {
			task, err := a.workflow.Get(ctx, session)
			if err != nil {
				return nil, err
			}
			// finish_task can also close the last in-progress step implicitly.
			steps := slices.Clone(task.Steps)
			for i := range steps {
				if steps[i].Status == "in_progress" {
					steps[i].Status = "completed"
				}
			}
			if err := checkPlanEvidence(ctx, task, steps); err != nil {
				return nil, err
			}
		}
		if err := a.observeCompletion(ctx, session); err != nil {
			if errors.Is(err, errWorkspaceVerification) {
				return nil, fmt.Errorf("%w. Retrying cannot help: call finish_task with status partial and say what could not be verified", err)
			}
			return nil, err
		}
	}
	return a.workflow.FinishWithReason(ctx, session, input.Status, input.Summary, input.NoChangeReason, checkCommands())
}

func (a *agent) workflowAskUser(_ *generationRun, session string, ctx context.Context, call tools.ToolCall) (any, error) {
	q, err := interaction.DecodeQuestion(call.Input)
	if err != nil {
		return nil, err
	}
	q.SessionID = session
	answer, err := a.questions.Ask(ctx, q)
	return map[string]string{"user_response": answer}, err
}

func learnedContextProvider(p provider.Provider) provider.Provider {
	if learned := learnedContext(p.Model()); learned >= 4096 && learned < p.Model().ContextWindow {
		if controller, ok := p.(provider.ContextWindowController); ok {
			if next, err := controller.WithContextWindow(learned); err == nil {
				p = next
			}
		}
	}

	return p
}

func prefetchWorkflowTools(run *generationRun, content string) {
	if run.contract != nil && run.contract.Kind == "verify" {
		run.selected["run_checks"] = true
	}
	if run.mode == workflow.Plan && requiresStructuredPlan(content) {
		run.requiresPlan = true
	}
	if run.mode != workflow.Execute {
		return
	}
	if run.contract == nil || run.contract.Kind == "change" {
		for _, name := range []string{"edit", "write", "patch", "run_checks"} {
			run.selected[name] = true
		}
	}
}
func hasToolHint(content string, terms ...string) bool {
	for _, term := range terms {
		if strings.Contains(content, term) {
			return true
		}
	}
	return false
}
func prefetchCommandTools(run *generationRun, content string) {
	lower := strings.ToLower(content)
	if hasToolHint(lower, "terminal", "comando", "command", "script", "execute", "executar") {
		run.selected["bash"] = true
	}
	if hasToolHint(lower, "background", "segundo plano", "process_start", "process_status", "process_stop", "process_write") {
		for _, name := range []string{"process_start", "process_status", "process_stop", "process_write"} {
			run.selected[name] = true
		}
	}
	if hasToolHint(lower, "teste", "test", "valid", "verifi") {
		run.selected["run_checks"] = true
		run.selected["discover_checks"] = true
		run.selected["bash"] = true
	}
}
func renewPrefetchedTools(run *generationRun) {
	for name := range run.selected {
		if coreSchema(name) {
			continue
		}
		if run.toolLeases == nil {
			run.toolLeases = map[string]int{}
		}
		if _, ok := run.toolLeases[name]; !ok {
			run.toolLeases[name] = run.steps + 8
		}
	}
}

func requestedToolAvailable(run *generationRun, name string) bool {
	for _, tool := range run.available {
		if tool.Info().Name == name && runAllowsTool(run, tool) {
			return true
		}
	}
	return false
}
func clearOptionalTools(run *generationRun) {
	for name := range run.selected {
		unloadOptionalTool(run, name)
	}
}
func unloadOptionalTool(run *generationRun, name string) {
	if !coreSchema(name) {
		delete(run.selected, name)
		delete(run.toolLeases, name)
	}
}
