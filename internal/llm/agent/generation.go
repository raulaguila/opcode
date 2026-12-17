package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/llm/provider"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/logging"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/pubsub"
	"github.com/raulaguila/opcode/internal/workflow"
)

// generationState owns one run's history and bounded recovery attempts.
// No stage replays completed tool effects or grants permissions.
type generationState struct {
	subtasks                                    *subtaskRun
	outputRepairs                               int
	agent                                       *agent
	ctx                                         context.Context
	sessionID                                   string
	run                                         *generationRun
	history                                     []message.Message
	signatures                                  [][32]byte
	seen                                        map[[32]byte]bool // every batch this run made, to tell new work from circling
	stale                                       int               // batches in a row that only repeated earlier ones
	startCost                                   float64           // the session's cost when this turn began; -1 until read
	pushedPartial                               bool              // a partial finish with failing checks was sent back once
	repairs, contextRetries, finalAnswerRetries int
}

// stallSteps is how many batches in a row may only repeat earlier ones before
// the run stops: the guard against circling now that steps have no cap.
const stallSteps = 12

func (a *agent) prepareGenerationHistory(ctx context.Context, sessionID, content string, attachmentParts []message.ContentPart, run *generationRun) ([]message.Message, error) {
	msgs, err := a.generationMessages(ctx, sessionID, content)
	if err != nil {
		return nil, err
	}
	userMsg, err := a.createUserMessage(ctx, sessionID, content, attachmentParts)
	if err != nil {
		return nil, fmt.Errorf("failed to create user message: %w", err)
	}
	run.startMessageID = userMsg.ID
	run.turnMessageID = userMsg.ID
	if resumingRequest(content) {
		resumeGenerationRequirements(run, msgs)
	}
	a.prefetchTools(run, content)
	if run.changing() {
		objective, feedback := taskContext(content)
		run.progress.objective = tools.Clip(objective, 1400)
		run.progress.feedback = feedback
	}
	history, err := a.bootstrap(ctx, sessionID, content, append(msgs, userMsg), run)
	if err != nil {
		return nil, err
	}
	if guidance := taskGuidance(run, taskObjective(content)); guidance != "" {
		note, err := a.createApplicationMessage(ctx, sessionID, "Opcode guidance: "+guidance, nil)
		if err != nil {
			return nil, err
		}
		history = append(history, note)
	}
	if stage := run.startStages(); stage != "" && !run.guarded() {
		note, err := a.createApplicationMessage(ctx, sessionID, stage, nil)
		if err != nil {
			return nil, err
		}
		history = append(history, note)
	}
	if err := a.beginGenerationWorkflow(ctx, sessionID, content, run); err != nil {
		return nil, err
	}
	return history, nil
}

// Only the provider boundary, before dispatch, may authorize regeneration.
var errTruncatedGeneration = errors.New("generation interrupted before any tool dispatch")

func (g *generationState) recoverStream(agentMessage message.Message, err error) (bool, error) {
	if errors.Is(err, errTruncatedGeneration) && g.run.delegatedChange() && g.ctx.Err() == nil && g.outputRepairs < 2 && !g.agent.hasInstructions(g.sessionID) {
		g.outputRepairs++
		g.agent.observePhase(g.sessionID, "repair", 0)
		note := fmt.Sprintf("Output recovery %d/2. The last generation exceeded its token limit. Its entire batch was discarded before dispatch. Do not continue the broken JSON or repeat previous successful actions. Generate one fresh, complete tool call only. Split the remaining change into small replacements, under 20 lines each. No whole-file rewrite.", g.outputRepairs)
		if err := g.stageNote(note + g.changeReminder()); err != nil {
			return false, err
		}
		return true, nil
	}

	if g.finalAnswerRetries < 1 && errors.Is(err, provider.ErrInvalidFinalAnswer) && g.ctx.Err() == nil && len(agentMessage.ToolCalls()) == 0 && agentMessage.Content().String() == "" && agentMessage.ReasoningContent().Thinking == "" {
		g.finalAnswerRetries++
		g.agent.observePhase(g.sessionID, "repair", 0)
		correction, e := g.agent.createApplicationMessage(g.ctx, g.sessionID, "Application protocol correction: the final reply had invalid JSON fields. Return a valid reply using the advertised final response schema and answer the original request in its language. Keep all completed actions and real tool results; do not repeat edits or commands. This correction grants no permissions.", nil)
		if e != nil {
			return false, e
		}
		g.history = append(g.history, correction)
		return true, nil
	}
	// Retry generation only: no tools execute before a complete response.
	if g.contextRetries < 2 && len(agentMessage.ToolCalls()) == 0 && agentMessage.Content().String() == "" && agentMessage.ReasoningContent().Thinking == "" && g.agent.adaptContext(g.run, err) {
		g.contextRetries++
		g.agent.observePhase(g.sessionID, "repair", 0)
		g.agent.Publish(pubsub.UpdatedEvent, AgentEvent{Type: AgentEventTypeInstructions, SessionID: g.sessionID, Progress: "Context limit reduced after provider memory/context failure; retrying generation only"})
		return true, nil
	}
	if errors.Is(err, context.Canceled) {
		agentMessage.AddFinish(message.FinishReasonCanceled)
		g.agent.messages.Update(context.Background(), agentMessage)
		return false, ErrRequestCancelled
	}
	return false, fmt.Errorf("failed to process events: %w", err)

}
func (g *generationState) checkRepetition(agentMessage message.Message, toolResults *message.Message) error {
	if toolResults != nil && len(agentMessage.ToolCalls()) > 0 && !g.agent.hasInstructions(g.sessionID) {
		if g.run != nil {
			for _, attempts := range g.run.progress.createFailures {
				if attempts >= 4 {
					return errors.New("stopped repeated attempts to create an existing file; use a non-empty old_string to edit it")
				}
			}
		}
		if g.subtasks != nil && agentMessage.FinishReason() == message.FinishReasonToolUse {
			return g.trackSubtask(agentMessage.ToolCalls(), toolResults.ToolResults())
		}
		signature := toolSignature(agentMessage.ToolCalls(), toolResults)
		if g.seen == nil {
			g.seen = map[[32]byte]bool{}
		}
		if g.seen[signature] {
			g.stale++
		} else {
			g.seen[signature], g.stale = true, 0
		}
		if g.stale >= stallSteps {
			return fmt.Errorf("no progress in %d steps: each one repeated an earlier call; task saved for resumption", stallSteps)
		}
		g.signatures = append(g.signatures, signature)
		if len(g.signatures) > 10 {
			g.signatures = g.signatures[1:]
		}
		repeats := 0
		for _, value := range g.signatures {
			if value == signature {
				repeats++
			}
		}
		if repeats >= 4 {
			return fmt.Errorf("repeated tool calls without progress; task saved for resumption")
		}
		// A call that fails the same way three times will not pass on a fourth;
		// small models otherwise spend the whole run retrying it.
		if repeats >= 3 && allToolsFailed(toolResults) {
			return fmt.Errorf("%s failed 3 times with the same error; task saved for resumption", agentMessage.ToolCalls()[0].Name)
		}
	}

	return nil
}
func (g *generationState) applyInstructions(continueTools bool) (bool, error) {
	instructions := g.agent.takeInstructions(g.run, !continueTools)
	for _, instruction := range instructions {
		msg, err := g.agent.createUserMessage(g.ctx, g.sessionID, instruction.content, instruction.parts)
		if err != nil {
			return false, fmt.Errorf("failed to save new instruction: %w", err)
		}
		g.history = append(g.history, msg)
		g.agent.prefetchTools(g.run, instruction.content)
	}
	if len(instructions) > 0 {
		if g.subtasks != nil {
			g.subtasks.watch = cycleWatch{}
			g.subtasks.accepted = nil
			g.subtasks.freshDiagnostic = false
		}
		g.run.progress.resetReads()
		clear(g.run.progress.createFailures)
		g.signatures, g.stale = g.signatures[:0], 0
		g.repairs = 0
		g.agent.Publish(pubsub.UpdatedEvent, AgentEvent{Type: AgentEventTypeInstructions, SessionID: g.sessionID, Progress: "New instructions applied"})
	}

	return len(instructions) > 0, nil
}
func (g *generationState) validateTask() (bool, error) {
	if g.agent.workflow == nil || g.run.mode == workflow.Ask {
		return false, nil
	}
	task, err := g.completionTask()
	if err != nil {
		return false, err
	}
	problem := g.taskCompletionProblem(task)
	if task.Status == "partial" && problem != "" && !g.pushedPartial && g.run.mode == workflow.Execute && len(checkCommands()) > 0 {
		// One more try before giving up: small models stop at the first red check.
		g.pushedPartial = true
		problem = "You finished as partial while the configured checks have not passed: " + problem + ". Run the checks; if one fails, read its output, fix what it names and run it again, then finish again. Finish partial only if this second attempt also fails, and say why."
	} else if problem == "" || task.Status == "blocked" || task.Status == "partial" {
		return false, nil
	}
	if g.repairs >= 2 {
		return false, fmt.Errorf("task cannot be concluded: %s", problem)
	}
	g.repairs++
	g.agent.observePhase(g.sessionID, "repair", 0)
	correction, err := g.agent.createApplicationMessage(g.ctx, g.sessionID, "Application validation: "+problem, nil)
	if err != nil {
		return false, err
	}
	g.history = append(g.history, correction)
	g.run.selected["run_checks"] = true
	g.acceptInstructions()
	return true, nil
}
func (g *generationState) validateRequiredCalls() (bool, error) {
	missing := missingRequiredCalls(g.run, g.history)
	if len(missing) == 0 || g.taskPartial() {
		return false, nil
	}
	if g.repairs >= 2 {
		return false, fmt.Errorf("required actions remain unverified: %s; progress preserved", strings.Join(missing, ", "))
	}
	g.repairs++
	g.agent.observePhase(g.sessionID, "repair", 0)
	correction, err := g.agent.createApplicationMessage(g.ctx, g.sessionID, "Application validation: explicitly requested actions lack successful receipts: "+strings.Join(missing, ", ")+". Perform these authorized steps before concluding; use partial/blocked if unable. Do not repeat completed side effects.", nil)
	if err != nil {
		return false, err
	}
	g.history = append(g.history, correction)
	for name := range g.run.requiredCalls {
		g.run.toolLeases[name] = g.run.steps + 8
		g.run.selected[name] = true
	}
	g.acceptInstructions()
	return true, nil
}
func (g *generationState) completed(agentMessage message.Message) AgentEvent {
	for i := len(g.history) - 1; i >= 0; i-- {
		if g.history[i].ID == agentMessage.ID {
			agentMessage = g.history[i]
			break
		}
	}
	if agentMessage.FinishReason() == message.FinishReasonPermissionDenied {
		return AgentEvent{Outcome: "blocked", Type: AgentEventTypeResponse, Message: agentMessage, Done: true}
	}
	outcome := "completed"
	if g.agent.workflow != nil {
		task, err := g.agent.workflow.Get(g.ctx, g.sessionID)
		// The reply passed validation but the model never called finish_task:
		// record the verified work as done, through finish_task's own checks.
		if err == nil && task.Status == "in_progress" && g.run.mode == workflow.Execute && task.HasFileChanges() {
			if finished, ferr := g.agent.workflow.Finish(g.ctx, g.sessionID, "completed", tools.Clip(agentMessage.Content().String(), 1500), checkCommands()); ferr == nil {
				task = finished
			}
		}
		if err == nil && (task.Status == "blocked" || task.Status == "partial" || task.Status == "planned") {
			outcome = task.Status
		}
	}
	return AgentEvent{
		Outcome: outcome,
		Type:    AgentEventTypeResponse,
		Message: agentMessage,
		Done:    true,
	}
}
func (g *generationState) validateCompletion() (bool, error) {
	if retry, err := g.validateTask(); retry || err != nil {
		return retry, err
	}
	return g.validateRequiredCalls()
}
func (g *generationState) appendOperation(agentMessage message.Message, toolResults *message.Message) {
	resultCount := 0
	if toolResults != nil {
		resultCount = len(toolResults.ToolResults())
	}
	logging.Info("Agent operation completed", "finish_reason", agentMessage.FinishReason(), "tool_results", resultCount)
	g.history = append(g.history, agentMessage)
	if toolResults != nil {
		g.history = append(g.history, *toolResults)
	}
}
func (g *generationState) advance() error {
	if g.run.limits.MaxSteps > 0 && g.run.steps >= g.run.limits.MaxSteps {
		return fmt.Errorf("agent step limit reached (%d); progress saved", g.run.limits.MaxSteps)
	}
	if g.run.toolBytes >= g.run.limits.ToolBudget {
		return fmt.Errorf("tool result budget reached (%d bytes); progress saved", g.run.limits.ToolBudget)
	}
	if err := g.costBudget(); err != nil {
		return err
	}
	g.run.steps++
	return g.ctx.Err()
}

// costBudget stops the turn once it has spent runtime.maxCost dollars: the
// one cap an unattended run keeps. Local models cost nothing and never stop.
func (g *generationState) costBudget() error {
	limit := g.run.limits.MaxCost
	if limit <= 0 {
		return nil
	}
	saved, err := g.agent.sessions.Get(g.ctx, g.sessionID)
	if err != nil {
		return nil // the cost is unknown: the provider's own errors still stop the run
	}
	if g.startCost < 0 {
		g.startCost = saved.Cost
	}
	if spent := saved.Cost - g.startCost; spent >= limit {
		return fmt.Errorf("cost budget reached ($%.2f of $%.2f); progress saved", spent, limit)
	}
	return nil
}

func (a *agent) generationMessages(ctx context.Context, sessionID, content string) ([]message.Message, error) {
	msgs, err := a.historySinceSummary(ctx, sessionID)
	if err == nil && len(msgs) == 0 {
		go a.generateInitialTitle(ctx, sessionID, content)
	}
	return msgs, err
}
func (a *agent) historySinceSummary(ctx context.Context, sessionID string) ([]message.Message, error) {
	saved, err := a.sessions.Get(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("failed to get session: %w", err)
	}
	var msgs []message.Message
	if store, ok := a.messages.(interface {
		ListFrom(context.Context, string, string) ([]message.Message, error)
	}); ok && saved.SummaryMessageID != "" {
		msgs, err = store.ListFrom(ctx, sessionID, saved.SummaryMessageID)
	} else {
		msgs, err = a.messages.List(ctx, sessionID)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to list messages: %w", err)
	}
	return generationSummaryHistory(msgs, saved.SummaryMessageID), nil
}
func (a *agent) generateInitialTitle(ctx context.Context, sessionID, content string) {
	defer logging.RecoverPanic("agent.Run", func() { logging.ErrorPersist("panic while generating title") })
	// A short turn ends before a slower title model replies; the title outlives it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := a.generateTitle(ctx, sessionID, content); err != nil {
		logging.ErrorPersist(fmt.Sprintf("failed to generate title: %v", err))
	}
}
func generationSummaryHistory(msgs []message.Message, summaryID string) []message.Message {
	if summaryID == "" {
		return msgs
	}
	for i, msg := range msgs {
		if msg.ID == summaryID {
			msgs = msgs[i:]
			msgs[0].Role = message.User
			break
		}
	}
	return msgs
}
func resumeGenerationRequirements(run *generationRun, msgs []message.Message) {
	for _, msg := range slices.Backward(msgs) {

		if msg.Role != message.User || msg.IsApplication() || strings.HasPrefix(msg.Content().Text, "Application validation:") || resumingRequest(msg.Content().Text) {
			continue
		}
		requiredToolCalls(msg.Content().Text, run)
		run.startMessageID = msg.ID
		break
	}
}
func (a *agent) beginGenerationWorkflow(ctx context.Context, sessionID, content string, run *generationRun) error {
	if a.workflow == nil {
		return nil
	}
	if err := a.observeWorkspace(ctx, sessionID); err != nil {
		logging.Warn("Workspace validation unavailable", "error", err)
	}
	if run.mode != workflow.Execute {
		return nil
	}
	requires := run.contract != nil && run.contract.Kind == "change"
	_, err := a.workflow.BeginTurn(ctx, sessionID, requires, resumingRequest(content))
	return err
}

func (g *generationState) completionTask() (workflow.Task, error) {
	fingerprintErr := g.agent.observeCompletion(g.ctx, g.sessionID)
	task, err := g.agent.workflow.Get(g.ctx, g.sessionID)
	if err != nil {
		return task, err
	}
	if errors.Is(fingerprintErr, errWorkspaceVerification) && task.HasFileChanges() && !task.WorkspaceRequired {
		return g.agent.workflow.FinishWithReason(g.ctx, g.sessionID, "partial", tools.Clip("Files saved and affected contents verified; workspace/check validation unavailable: "+fingerprintErr.Error(), 2000), "", nil)
	}
	if fingerprintErr != nil && g.run.mode == workflow.Execute && (task.Changed || len(task.Checks) > 0 || task.Status == "completed") {
		return task, fmt.Errorf("cannot verify current files: %w", fingerprintErr)
	}
	if !g.uncheckedChanges(task) {
		return task, nil
	}
	_, err = g.agent.workflow.FinishWithReason(g.ctx, g.sessionID, "partial", "File changes applied; no configured checks are available to verify this revision", "", nil)
	if err != nil {
		return task, err
	}
	return g.agent.workflow.Get(g.ctx, g.sessionID)
}
func (g *generationState) uncheckedChanges(task workflow.Task) bool {
	return g.run.mode == workflow.Execute && task.Changed && !task.HasFileChanges() && len(task.Checks) == 0 && len(checkCommands()) == 0 && (g.run.contract == nil || len(g.run.contract.Checks) == 0) && task.Objective == "" && task.Status != "partial" && task.Status != "blocked"
}
func (g *generationState) taskCompletionProblem(task workflow.Task) string {
	if hold := g.run.repairNotice(); hold != "" {
		return hold
	}
	problem := task.CompletionProblem()
	if g.run.mode == workflow.Plan && g.run.requiresPlan && (strings.TrimSpace(task.Objective) == "" || len(task.Steps) == 0) {
		problem = "A structured saved plan was explicitly requested, but no valid objective and steps were saved. Call update_plan using its advertised argument schema to save objective, 1–24 steps and at least one criterion, then finish_task as planned. If unable to save the plan, mark the task blocked or partial instead of claiming success."
	}
	if task.Objective != "" && task.Status == "in_progress" {
		if g.run.mode == workflow.Plan && len(task.Steps) > 0 {
			return "The plan is saved. Call finish_task now with status planned and a summary. Leave future implementation steps pending."
		}
		problem = "An active plan remains unfinished. Update the steps and call finish_task (planned in plan mode; completed, partial or blocked in execute mode)."
		if len(task.Steps) > 0 && !slices.ContainsFunc(task.Steps, func(step workflow.Step) bool { return step.Status != "completed" }) {
			problem = "Every step is completed but finish_task has not succeeded. Call finish_task now; if it refused completed, fix what its error names or call it with status partial and explain why."
		}
	}
	if g.run.mode == workflow.Execute && (task.Changed || (g.run.contract != nil && len(g.run.contract.Checks) > 0)) {
		if why := task.ValidationProblem(checkCommands()); why != "" {
			problem = why
		}
	}
	return problem
}
func (g *generationState) acceptInstructions() {
	g.agent.runMu.Lock()
	defer g.agent.runMu.Unlock()
	if g.ctx.Err() == nil {
		g.run.accepting = true
	}
}
func (g *generationState) taskPartial() bool {
	if g.agent.workflow == nil {
		return false
	}
	task, err := g.agent.workflow.Get(g.ctx, g.sessionID)
	return err == nil && (task.Status == "partial" || task.Status == "blocked")
}

func (g *generationState) step() (bool, AgentEvent) {

	if err := g.advance(); err != nil {
		return true, g.agent.err(err)
	}
	reply, results, err := g.agent.streamAndHandleEvents(g.ctx, g.sessionID, g.providerHistory(), g.run)
	if err != nil {
		return g.streamFailure(reply, err)
	}

	g.appendOperation(reply, results)
	if err := g.validateBatch(); err != nil {
		return true, g.agent.err(err)
	}
	if err := g.checkRepetition(reply, results); err != nil {
		return true, g.agent.err(err)
	}
	continueTools := reply.FinishReason() == message.FinishReasonToolUse && results != nil
	instructions, err := g.applyInstructions(continueTools)
	if err != nil {
		return true, g.agent.err(err)
	}
	if continueTools && !instructions && g.run.guard == nil {
		if err := g.afterChange(reply, results); err != nil {
			return true, g.agent.err(err)
		}
	}
	if continueTools || instructions {
		return false, AgentEvent{}
	}
	retry, err := g.validateCompletion()
	if err != nil {
		return true, g.agent.err(err)
	}
	if retry {
		return false, AgentEvent{}
	}
	return true, g.completed(reply)
}
func (g *generationState) streamFailure(reply message.Message, err error) (bool, AgentEvent) {
	retry, failure := g.recoverStream(reply, err)
	if retry {
		return false, AgentEvent{}
	}
	return true, g.agent.err(failure)
}

func allToolsFailed(results *message.Message) bool {
	found := false
	for _, result := range results.ToolResults() {
		if !result.IsError {
			return false
		}
		found = true
	}
	return found
}
