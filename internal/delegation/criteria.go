package delegation

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/raulaguila/opcode/internal/localstate"
	"github.com/raulaguila/opcode/internal/workflow"
)

type criterion struct {
	ID          string   `json:"id"`
	Description string   `json:"description"`
	Status      string   `json:"status,omitempty"`
	Evidence    []string `json:"evidence,omitempty"`
}

func (r Request) criteria() []criterion {
	var rows []criterion
	for i, text := range r.Acceptance {
		rows = append(rows, criterion{ID: fmt.Sprintf("REQ-%03d", i+1), Description: text})
	}
	return rows
}

func (r Request) validateCriteria(p Project) error {
	if len(r.Acceptance) > 16 {
		return fmt.Errorf("maximum 16 criteria")
	}
	if r.Version < 0 || r.Version > 2 {
		return fmt.Errorf("unsupported contract_version")
	}
	if r.Version == 2 && len(r.Targets) == 0 {
		return fmt.Errorf("contract v2 requires explicit targets")
	}
	if r.Version != 2 && len(r.CriterionChecks) > 0 {
		return fmt.Errorf("criterion_checks requires contract v2")
	}
	seen := map[string]bool{}
	ids := map[string]bool{}
	for _, c := range r.criteria() {
		ids[c.ID] = true
		line := strings.ToLower(strings.Join(strings.Fields(c.Description), " "))
		if seen[line] {
			return fmt.Errorf("duplicate acceptance criteria")
		}
		for _, prefix := range []string{"not ", "não ", "nao "} {
			if seen[strings.TrimPrefix(line, prefix)] || seen[prefix+line] {
				return fmt.Errorf("contradictory acceptance criteria")
			}
		}
		seen[line] = true
	}
	checks := p.allChecks()
	for id, names := range r.CriterionChecks {
		if !ids[id] || len(names) == 0 || len(names) > 16 {
			return fmt.Errorf("invalid criterion mapping")
		}
		for i, name := range names {
			if _, ok := checks[name]; !ok || slices.Contains(names[:i], name) {
				return fmt.Errorf("unknown or duplicate check for %s", id)
			}
		}
	}
	return nil
}

func (t Task) unexpected() []string {
	var out []string
	for _, path := range t.Files {
		if len(t.Request.Targets) > 0 && !workflow.WithinTargets(t.Request.Targets, path) {
			out = append(out, path)
		}
	}
	return out
}

type resultArg struct {
	ID    string `json:"task_id"`
	Round int    `json:"round,omitempty"`
}

type metrics struct {
	Model       string  `json:"model,omitempty"`
	Input       int64   `json:"input_tokens,omitempty"`
	Output      int64   `json:"output_tokens,omitempty"`
	Requests    int     `json:"provider_requests,omitempty"`
	CPU         int64   `json:"worker_cpu_ms,omitempty"`
	PeakRSS     int64   `json:"worker_peak_rss_kib,omitempty"`
	AgentMS     int64   `json:"worker_ms,omitempty"`
	CheckMS     int64   `json:"checks_ms"`
	Passed      int     `json:"checks_passed"`
	SessionCost float64 `json:"session_cost_usd"`
}

func (t Task) measure() metrics {
	m := metrics{}
	if r := t.Report; r != nil {
		m.Model, m.Input, m.Output, m.Requests = r.Model, r.InputTokens, r.OutputTokens, r.Requests
		m.CPU, m.PeakRSS, m.AgentMS, m.SessionCost = r.CPU, r.PeakRSS, r.DurationMS, r.Cost
	}
	for _, c := range t.Checks {
		m.CheckMS += c.Duration
		if c.Passed {
			m.Passed++
		}
	}
	return m
}

type reviewReport struct {
	Metrics metrics `json:"metrics"`
	Task
	Version    int         `json:"contract_version"`
	Criteria   []criterion `json:"acceptance"`
	Unexpected []string    `json:"unexpected_changes,omitempty"`
	Risks      []string    `json:"risks"`
}

func (t Task) summary() reviewReport {
	out := reviewReport{Task: t, Metrics: t.measure(), Version: max(1, t.Request.Version), Criteria: t.Request.criteria(), Unexpected: t.unexpected(), Risks: []string{"Agent claims are unverified. Check actual coverage and semantics independently before applying."}}
	if len(out.Unexpected) > 0 {
		out.Risks = append(out.Risks, "Changes outside declared targets.")
	}
	for i, c := range out.Criteria {
		names := t.Request.CriterionChecks[c.ID]
		c.Status = "unverified"
		for _, check := range t.Checks {
			if len(names) > 0 && !slices.Contains(names, check.Name) {
				continue
			}
			if !slices.Contains(c.Evidence, check.Name) {
				c.Evidence = append(c.Evidence, check.Name)
			}
			if !check.Passed {
				c.Status = "failed"
			}
		}
		if c.Status != "failed" && len(names) > 0 && len(c.Evidence) == len(names) && t.completed() {
			c.Status = "checks_passed"
		}
		out.Criteria[i] = c
	}
	return out
}
func (d *Service) history(t Task, round int) (Task, error) {
	if round <= 0 || round >= t.Round {
		return Task{}, fmt.Errorf("invalid prior round")
	}
	var old Task
	path := filepath.Join(d.dir(t.ID), "history", fmt.Sprintf("round-%02d.json", round))
	if localstate.Read(path, 4<<20, &old) != nil || old.Round != round || old.ID != t.ID || !sameRequest(old.Request, t.Request) || old.Project != t.Project {
		return Task{}, fmt.Errorf("round unavailable")
	}
	return old, nil
}

func (d *Service) result(_ context.Context, a resultArg) (any, error) {
	t, err := d.get(a.ID)
	if err != nil {
		return nil, err
	}
	if a.Round != 0 && a.Round != t.Round {
		t, err = d.history(t, a.Round)
		if err != nil {
			return nil, err
		}
	}
	if _, err = t.rules(d.cfg.Projects[t.Project]); err != nil {
		return nil, err
	}
	return t.summary(), nil
}

func (d *Service) stalled(t Task, feedback string) bool {
	if t.Round < 2 {
		return false
	}
	old, err := d.history(t, t.Round-1)
	if err != nil {
		return false
	}
	return old.Revision == t.Revision && (t.Error != "" && old.Error == t.Error || strings.EqualFold(strings.TrimSpace(t.Feedback), strings.TrimSpace(feedback)))
}
