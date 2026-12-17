package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/workflow"
)

// A target is a unit of work, not an acceptance criterion. Targets can be
// optional and edits to a dependency can precede edits to its caller.
type changeStages struct {
	targets    []string
	objectives map[string]string
	observed   map[string]bool
	checks     int
}

func (r *generationRun) delegatedChange() bool {
	return r.changing() && os.Getenv("OPCODE_DELEGATED_WORKER") == "1"
}

func (r *generationRun) startStages() string {
	if !r.delegatedChange() || len(r.contract.Targets) < 2 || r.progress.objective == "" {
		return ""
	}
	// Prefer the order of the request when it names files explicitly.
	targets := slices.Clone(r.contract.Targets)
	position := func(path string) int {
		i := strings.Index(r.progress.objective, filepath.Base(path))
		if i < 0 {
			return len(r.progress.objective)
		}
		return i
	}
	slices.SortStableFunc(targets, func(a, b string) int { return position(a) - position(b) })
	r.stages = changeStages{targets: targets, observed: map[string]bool{}, objectives: stageObjectives(targets, r.progress.objective)}
	return r.stages.focus(nil)
}

// Copy task clauses verbatim, without inventing requirements for files
// that are not mentioned. The full objective and acceptance stay in force.
func stageObjectives(targets []string, objective string) map[string]string {
	result := map[string]string{}
	var current []string
	for _, clause := range strings.Split(strings.ReplaceAll(objective, "\n", ". "), ". ") {
		var mentioned []string
		for _, path := range targets {
			if strings.Contains(clause, filepath.Base(path)) {
				mentioned = append(mentioned, path)
			}
		}
		if len(mentioned) > 0 {
			current = mentioned
		}
		for _, path := range current {
			if result[path] != "" {
				result[path] += ". "
			}
			result[path] += clause
		}
	}
	return result
}

func (s *changeStages) focus(paths []string) string {
	if len(s.targets) == 0 {
		return ""
	}
	for i, target := range s.targets {
		if slices.ContainsFunc(paths, func(p string) bool { return workflow.WithinTargets([]string{target}, p) }) {
			continue
		}
		var related []string
		for _, other := range s.targets {
			if other != target && s.objectives[target] != "" && s.objectives[target] == s.objectives[other] {
				related = append(related, other)
			}
		}
		encoded, _ := tools.MarshalRedacted(map[string]any{"target": target, "related_targets": related, "objective_excerpt": tools.Clip(s.objectives[target], 850)})
		return fmt.Sprintf("Implementation stage %d/%d. Focus on %s if required. If targets share a rule, implement it once and reuse it in the other files. Read relevant definitions and callers, then make exact edits. Finish the related changes before moving on. Fix compilation errors first. A target is a scope boundary, not a requirement to edit it.", i+1, len(s.targets), encoded)
	}
	return "Integration stage. Review the combined changes against each requirement, especially shared logic, edge cases and preserved behavior. A passing local check covers only part of the contract. Fix outstanding gaps before finishing."
}

// At most one automatic check per newly reached target, plus two repair
// checkpoints. A model-requested check following a write takes precedence.
func (s *changeStages) checkpoint(paths []string, alreadyChecked bool) bool {
	fresh := false
	for _, target := range s.targets {
		if !s.observed[target] && slices.ContainsFunc(paths, func(p string) bool { return workflow.WithinTargets([]string{target}, p) }) {
			s.observed[target] = true
			fresh = true
		}
	}
	if alreadyChecked || len(paths) == 0 || s.checks >= len(s.targets)+2 {
		return false
	}
	return fresh || len(s.observed) == len(s.targets)
}

func (g *generationState) afterChange(reply message.Message, results *message.Message) error {
	r := g.run
	if len(r.stages.targets) == 0 || g.agent.workflow == nil || results == nil || g.agent.hasInstructions(g.sessionID) || g.ctx.Err() != nil {
		return nil
	}
	wrote, checked := false, false
	rr := results.ToolResults()
	for i, call := range reply.ToolCalls() {
		if i >= len(rr) {
			return nil
		}
		switch call.Name {
		case tools.EditToolName, tools.WriteToolName, tools.PatchToolName:
			if !rr[i].IsError {
				wrote, checked = true, false
			}
		case "run_checks":
			checked = true
		case "finish_task":
			if !rr[i].IsError {
				return nil
			}
		}
	}
	if !wrote {
		return nil
	}
	task, err := g.agent.workflow.Get(g.ctx, g.sessionID)
	if err != nil {
		return err
	}
	paths := verifiedTargets(g.ctx, task)
	if !r.stages.checkpoint(paths, checked) {
		return nil
	}
	if len(r.contract.Checks) > 0 && r.toolBytes < r.limits.ToolBudget && r.selected["run_checks"] && requestedToolAvailable(r, "run_checks") {
		if err := g.incrementalCheck(); err != nil {
			return err
		}
	}
	return g.stageNote(r.stages.focus(paths))
}

func (g *generationState) stageNote(text string) error {
	note, err := g.agent.createApplicationMessage(g.ctx, g.sessionID, text, nil)
	if err == nil {
		g.history = append(g.history, note)
	}
	return err
}

// Use the ordinary secured batch path for authorization, hooks, budget,
// cancellation and revision-bound receipts. Never run host-only validators.
func (g *generationState) incrementalCheck() error {
	return g.runStageChecks("incremental")
}
func (g *generationState) runStageChecks(origin string) error {
	r := g.run
	names := r.contract.Checks
	commands := checkCommands()
	for _, name := range names {
		if commands[name] == "" {
			return fmt.Errorf("unconfigured incremental check %q", name)
		}
	}
	raw, err := json.Marshal(map[string][]string{"names": names})
	if err != nil {
		return err
	}
	call := message.ToolCall{ID: uuid.NewString(), Name: "run_checks", Type: "function", Input: string(raw), Finished: true, Origin: origin}
	msg, err := g.agent.messages.Create(g.ctx, g.sessionID, message.CreateMessageParams{Role: message.Assistant, Parts: []message.ContentPart{call}})
	if err != nil {
		return err
	}
	g.agent.finishMessage(g.ctx, &msg, message.FinishReasonToolUse)
	if origin == "incremental" {
		r.stages.checks++
	}
	ctx := g.agent.toolExecutionContext(g.ctx, g.sessionID, msg.ID)
	result, err := g.agent.executeToolBatch(ctx, g.sessionID, &msg, r)
	if err != nil {
		return err
	}
	g.appendOperation(msg, result)
	if msg.FinishReason() == message.FinishReasonPermissionDenied {
		return fmt.Errorf("incremental validation denied")
	}
	return nil
}
