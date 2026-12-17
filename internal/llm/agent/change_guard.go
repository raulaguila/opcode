package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
)

// Only delegated, target-confined workers may undo their own writes. Each
// accepted batch becomes the reference for the next, even on a red base.
type changeGuard struct {
	point      tools.Savepoint
	group      dependencyRepair
	reference  checkOutcomes
	latest     checkOutcomes
	repair     string
	retryPaths []string
}

func (r *generationRun) guarded() bool {
	return r.delegatedChange() && len(r.contract.Targets) > 0 && len(r.contract.Checks) > 0 && os.Getenv("OPCODE_DELEGATED_TARGETS") != ""
}

const buildRepair = "Repair compilation before advancing. For a signature mismatch, locate the definition and its callers first. Change the signature, calls and any new variable uses together. Use a single patch or a short sequence of exact edits."

func (g *generationState) beginGuard() error {
	r := g.run
	if !r.guarded() {
		return nil
	}
	if g.agent.workflow == nil || !r.selected["run_checks"] || !requestedToolAvailable(r, "run_checks") {
		return errors.New("cannot establish a validation baseline without the configured checks")
	}
	r.guard = &changeGuard{}
	if err := g.runStageChecks("baseline"); err != nil {
		return err
	}
	if r.guard.latest == nil {
		return errors.New("could not verify the baseline check results; no edits started")
	}
	r.guard.reference, r.guard.latest = r.guard.latest, nil
	note := "Baseline recorded before editing. Existing failures are the starting point. Edits are checked automatically. Related signature and caller changes can span a few consecutive edits. If a batch is rolled back, read the restored source before trying a different fix."
	if feedback := r.progress.feedback; feedback != "" {
		note += " The last revision was returned for repair. Passing local checks alone does not resolve this review. Revisit the implementation against this review data: " + feedback
	}
	for _, out := range r.guard.reference {
		if out.build {
			if err := g.locateDependency(r.guard.reference); err != nil {
				return err
			}
			r.guard.repair = buildRepair
			return g.stageNote(note + " " + buildRepair)
		}
	}
	return g.stageNote(note)
}

// Recording succeeds only with real results for every required command on
// the same workspace digest. Partial model-requested checks cannot substitute.
func (b *toolBatchExecution) captureReport(before string, result tools.ToolResponse) {
	guard := b.run.guard
	if guard == nil {
		return
	}
	guard.latest = nil
	task, err := b.agent.workflow.Get(b.ctx, b.sessionID)
	if err != nil || before == "" || before != task.Digest {
		return
	}
	outcomes, err := readOutcomes(result.Content, b.run.contract.Checks)
	if err != nil {
		return
	}
	for name, out := range outcomes {
		found := false
		for _, receipt := range task.Validation {
			if receipt.Name == name && receipt.Digest == before && receipt.Revision == task.Revision && receipt.Passed == out.passed {
				found = true
				break
			}
		}
		if !found {
			return
		}
	}
	guard.latest = outcomes
}

// Restore via the same transaction and observers. If a file was changed
// outside this batch, the transaction refuses to replace it.
func (g *generationState) restorePending() error {
	guard := g.run.guard
	if guard == nil || !guard.point.Pending() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(g.ctx), 3*time.Second)
	defer cancel()
	ctx = g.agent.toolExecutionContext(ctx, g.sessionID, "rollback")
	if err := guard.point.Restore(ctx); err != nil {
		guard.point = tools.Savepoint{} // Never retry over a conflicting external edit.
		return fmt.Errorf("rollback refused; inspect the isolated workspace: %w", err)
	}
	guard.group = dependencyRepair{}
	guard.latest = nil
	g.run.progress.resetReads()
	return nil
}

func (g *generationState) validateBatch() error {
	r := g.run
	guard := r.guard
	if guard == nil || !guard.point.Pending() {
		return nil
	}
	if g.ctx.Err() != nil || g.agent.hasInstructions(g.sessionID) {
		return g.restorePending()
	}
	if guard.latest == nil {
		if r.toolBytes >= r.limits.ToolBudget || !r.selected["run_checks"] || !requestedToolAvailable(r, "run_checks") {
			return errors.New("validation unavailable; cannot retain unchecked changes")
		}
		if err := g.incrementalCheck(); err != nil {
			return err
		}
	}
	if guard.latest == nil {
		return errors.New("unverified check results; cannot retain unchecked changes")
	}
	if err := guard.point.Verify(g.ctx); err != nil {
		return fmt.Errorf("pending change conflict: %w", err)
	}
	paths := guard.point.Paths()
	reason := guard.reference.regression(guard.latest)
	if reason != "" {
		var relative []string
		for _, path := range paths {
			if rel, err := filepath.Rel(config.WorkingDirectory(), path); err == nil && filepath.IsLocal(rel) {
				relative = append(relative, filepath.ToSlash(rel))
			}
		}
		if guard.extendRepair(relative, guard.reference.dependencyProblems(guard.latest)) {
			if guard.group.turns == 1 || guard.group.turns == maxRepairTurns || guard.group.changed {
				return g.stageNote(guard.group.notice)
			}
			return nil
		}
		hint := "Use a single patch for related edits."
		for _, out := range guard.latest {
			if out.build {
				hint = buildRepair
				break
			}
		}
		if g.subtasks != nil {
			g.subtasks.rollbackEvidence(reason, guard.latest)
		}
		if err := g.restorePending(); err != nil {
			return err
		}
		guard.retryPaths = paths
		files, _ := tools.MarshalRedacted(relative)
		guard.repair = "Rollback: " + reason + ". Restored files " + tools.Clip(string(files), 500) + ". Prior accepted edits remain. Stay on this repair, read the restored lines, and change the approach. " + hint + " Do not advance the plan."
		return g.stageNote(guard.repair)
	}
	if g.subtasks != nil {
		g.subtasks.accepted = paths
	}
	guard.reference, guard.latest = guard.latest, nil
	guard.point = tools.Savepoint{}
	guard.group = dependencyRepair{}
	failing := false
	unknown := false
	for _, out := range guard.reference {
		failing = failing || !out.passed
		unknown = unknown || (!out.passed && len(out.failures) == 0)
	}
	if failing && len(guard.retryPaths) > 0 && !slices.ContainsFunc(paths, func(path string) bool { return slices.Contains(guard.retryPaths, path) }) {
		return g.stageNote("The last change was retained. The previous repair is still pending. " + guard.repair)
	}
	guard.retryPaths = nil
	guard.repair = ""
	for _, out := range guard.reference {
		if out.build {
			guard.repair = "Compilation is still failing. " + buildRepair
			return g.stageNote(guard.repair)
		}
	}
	if unknown {
		guard.repair = "Check still failing without an identifiable test. Inspect its output before advancing."
		return g.stageNote(guard.repair)
	}
	if g.subtasks != nil {
		return nil // The subtask scheduler selects the next context after validation.
	}
	task, err := g.agent.workflow.Get(g.ctx, g.sessionID)
	if err != nil {
		return err
	}
	focus := r.stages.focus(verifiedTargets(g.ctx, task))
	if focus == "" {
		return nil
	}
	return g.stageNote(focus)
}

func (r *generationRun) repairNotice() string {
	if r.guard == nil {
		return ""
	}
	if r.guard.group.notice != "" {
		return r.guard.group.notice
	}
	if r.guard.point.Pending() {
		return "Finish validation of this edit batch before marking steps complete."
	}
	return r.guard.repair
}

func (b *toolBatchExecution) guardContext(call message.ToolCall) context.Context {
	if guard := b.run.guard; guard != nil {
		switch call.Name {
		case tools.ViewToolName:
			return tools.WithPagedView(b.ctx)
		case tools.EditToolName, tools.WriteToolName, tools.PatchToolName:
			guard.latest = nil
			return tools.WithSavepoint(b.ctx, &guard.point)
		case "run_checks":
			guard.latest = nil
		}
	}
	return b.ctx
}
