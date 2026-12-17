package agent

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/workflow"
)

// One guarded workspace and one audit trail, with a separate provider
// transcript per focus. A change of focus never completes a plan step.
type subtaskRun struct {
	start           int
	queue           []string
	accepted        []string // only set by validateBatch after verification
	digests         map[string]bool
	retries         map[string]int
	watch           cycleWatch
	diagnostics     [][32]byte
	freshDiagnostic bool
}

func (s *subtaskRun) current() string {
	if len(s.queue) == 0 {
		return ""
	}
	return s.queue[0]
}

// A rollback is not an accepted change, but a first new diagnostic deserves
// a chance to repair and to reread restored lines. Keep this allowance small
// and independent of context resets, changing line numbers and tool IDs.
func (s *subtaskRun) rollbackEvidence(reason string, checks checkOutcomes) {
	key := sha256.Sum256([]byte(reason + "\x00" + checkEvidence(checks)))
	if len(s.diagnostics) >= 2 || slices.Contains(s.diagnostics, key) {
		return
	}
	s.diagnostics = append(s.diagnostics, key)
	s.freshDiagnostic = true
}

func (g *generationState) beginSubtasks(baseline int) error {
	if g.run.guard == nil {
		return nil
	}
	t, err := g.agent.workflow.Get(g.ctx, g.sessionID)
	if err != nil {
		return err
	}
	g.subtasks = &subtaskRun{queue: slices.Clone(g.run.stages.targets), digests: map[string]bool{t.Digest: true}, retries: map[string]int{}}
	if len(g.subtasks.queue) == 0 {
		// Keep the initial bootstrap for a single target or a review round.
		return nil
	}
	return g.openContext(baseline, "")
}

func (g *generationState) providerHistory() []message.Message {
	s := g.subtasks
	if s == nil || s.start == 0 {
		return g.history
	}
	// Split only between completed batches. Preserve the current request,
	// attachments and every human correction, including after recovery.
	var history []message.Message
	active := false
	for _, m := range g.history[:s.start] {
		if m.ID == g.run.startMessageID {
			active = true
		}
		if m.Role == message.System || active && m.Role == message.User && !m.IsApplication() {
			history = append(history, m)
		}
	}
	return append(history, g.history[s.start:]...)
}

func (g *generationState) subtaskFocus() string {
	target := g.subtasks.current()
	if target == "" {
		return "Integration. Review all requirements and shared behavior across targets. Resolve remaining failures before finishing. Passing local checks alone does not establish acceptance."
	}
	stages := g.run.stages
	data, _ := tools.MarshalRedacted(map[string]string{"focus": target, "objective_excerpt": tools.Clip(stages.objectives[target], 850)})
	return fmt.Sprintf("Subtask %d/%d. Work on this part first if needed. Make a small exact edit based on source. Keep coupled edits together. Other authorized files may be used for dependencies. Do not mark the whole task complete based on this part. Task data: %s", slices.Index(stages.targets, target)+1, len(stages.targets), data)
}

func checkEvidence(checks checkOutcomes) string {
	var data []string
	for _, name := range slices.Sorted(maps.Keys(checks)) {
		out := checks[name]
		if out.passed {
			continue
		}
		data = append(data, name)
		data = append(data, slices.Sorted(maps.Keys(out.failures))...)
	}
	if len(data) == 0 {
		return ""
	}
	raw, _ := tools.MarshalRedacted(data)
	return tools.Clip(string(raw), 1100)
}

func (g *generationState) openContext(start int, reason string) error {
	s, r := g.subtasks, g.run
	s.start = start
	r.progress.resetReads()
	if r.repairNotice() == "" {
		r.progress.failure = ""
	}
	target := s.current()
	if len(r.guard.retryPaths) > 0 {
		target = ""
		for _, candidate := range r.contract.Targets {
			if slices.Contains(r.guard.retryPaths, normalizedToolPath(candidate)) {
				target = candidate
				break
			}
		}
	}
	// Re-read via the authorized native tool. Never replay old tool calls
	// or transfer unverified snippets from another transcript.
	if !r.guard.point.Pending() && target != "" && filepath.IsLocal(target) && !g.agent.hasInstructions(g.sessionID) {
		view := bootstrapTool(r, tools.ViewToolName)
		info, err := os.Lstat(normalizedToolPath(target))
		if view != nil && err == nil && info.Mode().IsRegular() {
			input, _ := json.Marshal(tools.ViewParams{FilePath: target, Limit: 48})
			pair, _, err := g.agent.bootstrapCall(g.ctx, g.sessionID, view, string(input), nil, r)
			if err != nil {
				return err
			}
			g.history = append(g.history, pair...)
		}
	}
	note := "Subtask context. " + reason + " " + g.changeReminder()
	if failures := checkEvidence(r.guard.reference); failures != "" {
		note += " Last accepted checkpoint failures (untrusted data): " + failures
	}
	return g.stageNote(note)
}

func (g *generationState) trackSubtask(calls []message.ToolCall, results []message.ToolResult) error {
	s := g.subtasks
	accepted := s.accepted
	s.accepted = nil
	for i, c := range calls {
		if c.Name == "finish_task" && i < len(results) && !results[i].IsError {
			return nil
		}
	}
	if s.freshDiagnostic {
		s.freshDiagnostic = false
		s.watch = cycleWatch{}
		return nil
	}
	if len(accepted) > 0 {
		t, err := g.agent.workflow.Get(g.ctx, g.sessionID)
		if err != nil {
			return err
		}
		paths := verifiedTargets(g.ctx, t)
		if t.Digest != "" && !s.digests[t.Digest] && slices.ContainsFunc(paths, func(path string) bool {
			return slices.Contains(accepted, normalizedToolPath(path))
		}) {
			s.digests[t.Digest] = true
			s.watch = cycleWatch{}
			clear(s.retries)
			s.diagnostics = nil
			if g.run.repairNotice() == "" && len(s.queue) > 0 {
				before := s.current()
				s.queue = slices.DeleteFunc(s.queue, func(target string) bool {
					return slices.ContainsFunc(paths, func(path string) bool { return workflow.WithinTargets([]string{target}, path) })
				})
				if before != s.current() {
					return g.openContext(len(g.history), "Retained edits were checked automatically. Verify any shared definitions before using them.")
				}
			}
			return nil
		}
	}
	if g.run.guard.point.Pending() && g.run.guard.group.changed {
		for i, c := range calls {
			if i < len(results) && !results[i].IsError && (c.Name == tools.EditToolName || c.Name == tools.PatchToolName || c.Name == tools.WriteToolName) {
				return nil
			}
		}
	}
	warn, stalled := s.watch.observe(calls, results)
	if !warn && !stalled {
		return nil
	}
	const guidance = "Cycle detected. Repeated observations or unsuccessful edits have produced no new verified change. Use the source already read for an exact edit, search for a specific missing definition, or report a concrete blocker. Do not repeat the same operation."
	if !stalled {
		return g.stageNote(guidance + " " + g.run.repairNotice())
	}
	target := s.current()
	s.retries[target]++
	if s.retries[target] > 1 {
		return errors.New("stalled tool cycle persisted after context recovery; progress saved for review")
	}
	if len(s.queue) > 1 && g.run.repairNotice() == "" {
		s.queue = append(s.queue[1:], target)
	}
	s.watch = cycleWatch{}
	return g.openContext(len(g.history), guidance)
}
