package delegation

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/config"
)

// Only the host runs these commands. The worker receives a static hint on
// failure, never the command or candidate-controlled output.
type ValidationCheck struct {
	config.CheckConfig
	Hint string `json:"hint,omitempty"`
}

func (p Project) allChecks() map[string]config.CheckConfig {
	if len(p.ValidationChecks) == 0 {
		return p.Checks
	}
	out := make(map[string]config.CheckConfig, len(p.Checks)+len(p.ValidationChecks))
	maps.Copy(out, p.Checks)
	for name, c := range p.ValidationChecks {
		out[name] = c.CheckConfig
	}
	return out
}

func (p Project) validateChecks(name string) error {
	if len(p.Checks) == 0 || len(p.Checks)+len(p.ValidationChecks) > 16 {
		return fmt.Errorf("project %s needs 1–16 mandatory checks including a worker check", name)
	}
	if p.AutoRepairRounds < 0 || p.AutoRepairRounds > 2 {
		return fmt.Errorf("autoRepairRounds must be 0–2")
	}
	for id, c := range p.ValidationChecks {
		if _, duplicate := p.Checks[id]; duplicate || len(c.Hint) > 384 || containsSecret(c.Hint) || strings.ContainsRune(c.Hint, 0) {
			return fmt.Errorf("duplicate check or invalid validation hint in project %s", name)
		}
	}
	for id, check := range p.allChecks() {
		if !namePattern.MatchString(id) || strings.TrimSpace(check.Command) == "" || strings.ContainsRune(check.Command, 0) || len(check.Command) > 4096 || check.Timeout < 0 || check.Timeout > 600000 {
			return fmt.Errorf("invalid check in project %s", name)
		}
	}
	return nil
}

var errChecksFailed = errors.New("mandatory checks failed")

func (p Project) repairFeedback(t Task) string {
	var lines []string
	for _, check := range t.Checks {
		if check.Passed {
			continue
		}
		if check.ExitCode != 1 {
			return ""
		}
		label := check.Name
		message := "Reproduce the failure with run_checks and inspect the actual output."
		if c, ok := p.ValidationChecks[check.Name]; ok {
			label = "host validation"
			message = "This check runs after submission. " + c.Hint
		}
		var ids []string
		for id, names := range t.Request.CriterionChecks {
			if slices.Contains(names, check.Name) {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		lines = append(lines, strings.TrimSpace(strings.Join(ids, ",")+" "+label+": "+message))
	}
	if len(lines) == 0 {
		return ""
	}
	guidance := "Re-read the current files. Fix the failing behavior, preserve passing cases and rerun worker checks."
	if len(t.Files) == 0 {
		guidance = "The host found NO changed files. The original implementation failed validation. Use the failure details below to edit the requested source. A passing worker check alone cannot justify leaving this defect unchanged."
	}
	return guidance + "\n" + strings.Join(lines, "\n")
}

// Repair only a fresh failed implementation. A manual review, recheck,
// cancellation, policy error or interrupted recovery cannot authorize edits.
func (d *Service) repair(t Task, err error) (Task, bool, error) {
	p := d.cfg.Projects[t.Project]
	if !errors.Is(err, errChecksFailed) || t.ChecksOnly || t.Request.Version != 2 {
		return t, false, nil
	}
	if t.Round > p.AutoRepairRounds || p.MaxRounds > 0 && t.Round >= p.MaxRounds || t.Round > 1 && !t.AutoRepair {
		return t, false, nil
	}
	if t.Report == nil || (t.Report.Outcome != "completed" && t.Report.Outcome != "partial") {
		return t, false, nil
	}
	if t.Round > 1 {
		prior, readErr := d.history(t, t.Round-1)
		if readErr != nil || prior.Revision == t.Revision {
			return t, false, nil
		}
	}
	feedback := p.repairFeedback(t)
	if !validText(feedback, 8000) || containsSecret(feedback) {
		return t, false, nil
	}
	t.State, t.Error, t.Updated = "failed", err.Error(), time.Now().UTC()
	if saveErr := d.archiveAttempt(t); saveErr != nil {
		return t, false, saveErr
	}
	t.Round++
	t.AutoRepair = true
	t.Feedback = feedback
	t.prepare(false)
	return t, true, nil
}

func (d *Service) runRounds(ctx context.Context, t Task) {
	for {
		round, stop := context.WithTimeout(ctx, time.Duration(d.cfg.Timeout)*time.Second)
		err := round.Err()
		if err == nil {
			t.State = "running"
			err = d.checkpoint(&t, "checkout")
		}
		if err == nil {
			err = d.perform(round, &t, t.ChecksOnly)
		}
		if round.Err() != nil || err == nil {
			d.finish(round, t, err)
			stop()
			return
		}
		stop()
		next, retry, saveErr := d.repair(t, err)
		if !retry {
			d.finish(ctx, t, errors.Join(err, saveErr))
			return
		}
		t = next
	}
}
