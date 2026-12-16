package delegation

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/format"
	"github.com/raulaguila/opcode/internal/llm/tools/shell"
	"github.com/stretchr/testify/require"
)

func TestValidationPolicy(t *testing.T) {
	d, r := fixture(t)
	p := d.cfg.Projects[r.Project]
	p.ValidationChecks = map[string]ValidationCheck{"edge": {CheckConfig: config.CheckConfig{Command: "python3 protected.py"}, Hint: "Check empty input"}}
	r.Version = 2
	r.CriterionChecks = map[string][]string{"REQ-001": {"unit", "edge"}}
	require.NoError(t, r.validate(p))
	require.True(t, p.protected("protected.py"))
	require.NoError(t, p.validate(r.Project, d.cfg.State))
	task := storedTask(r)
	task.Files = []string{"code.txt"}
	markCompleted(&task)
	task.State = "review"
	task.Checks = []Check{{Name: "unit", Passed: true}}
	require.False(t, task.verified(p, task.Revision))
	task.Checks = append(task.Checks, Check{Name: "edge", Passed: true, Independent: true})
	require.True(t, task.verified(p, task.Revision))
	require.Equal(t, "checks_passed", task.summary().Criteria[0].Status)
	task.Checks[1] = task.Checks[0]
	require.False(t, task.verified(p, task.Revision))
	require.Equal(t, "unverified", task.summary().Criteria[0].Status)
	p.AutoRepairRounds = 3
	require.Error(t, p.validate(r.Project, d.cfg.State))
	p.AutoRepairRounds = 1
	p.ValidationChecks["unit"] = p.ValidationChecks["edge"]
	require.Error(t, p.validate(r.Project, d.cfg.State))
}

func TestIndependentRepair(t *testing.T) {
	if err := shell.SandboxProblem(); err != nil {
		t.Skip(err)
	}
	for _, tc := range []struct {
		name                     string
		budget, maxRounds, round int
		state                    string
	}{
		{"off", 0, 3, 1, "failed"}, {"success", 2, 3, 2, "review"}, {"unchanged", 2, 3, 2, "failed"}, {"limit", 2, 1, 1, "failed"}, {"budget", 1, 3, 2, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, r := fixture(t)
			p := d.cfg.Projects[r.Project]
			p.AutoRepairRounds, p.MaxRounds = tc.budget, tc.maxRounds
			p.ValidationChecks = map[string]ValidationCheck{"edge": {CheckConfig: config.CheckConfig{Command: "echo private-diagnostic; grep -q correct code.txt"}, Hint: "Check empty input"}}
			d.cfg.Projects[r.Project] = p
			r.Version = 2
			r.CriterionChecks = map[string][]string{"REQ-001": {"edge"}}
			d.runAgent = func(_ context.Context, task Task) (*format.Result, error) {
				body := "reviewed"
				if task.Round > 1 {
					if task.Session != "session" || task.Report != nil || task.Evidence != "" || len(task.Checks) != 0 {
						t.Error("stale repair state")
					}
					if tc.name == "success" {
						body += " correct"
					}
					if tc.name == "budget" {
						body += " retry"
					}
				}
				return &format.Result{SessionID: "session", Outcome: "completed"}, os.WriteFile(filepath.Join(d.tree(task.ID), "code.txt"), []byte(body), 0600)
			}
			out, err := d.create(t.Context(), r)
			require.NoError(t, err)
			task := waitTask(t, d, out.(Status).ID)
			require.Equal(t, tc.round, task.Round)
			require.Equal(t, tc.state, task.State, task)
			require.Equal(t, tc.state == "review", task.verified(p, task.Revision))
			require.NotContains(t, task.Checks[0].Output, "private-diagnostic")
			require.NotContains(t, d.arguments(task), "--check=edge")
			if task.Round > 1 {
				require.Contains(t, task.Feedback, "Check empty input")
				require.NotContains(t, task.Feedback, "private-diagnostic")
				old, err := d.history(task, 1)
				require.NoError(t, err)
				require.Equal(t, "failed", old.State)
				require.Equal(t, "failed", old.summary().Criteria[0].Status)
				require.False(t, old.verified(p, old.Revision))
			}
		})
	}
}

func TestRepairRequiresFreshActionableFailure(t *testing.T) {
	d, r := fixture(t)
	r.Version = 2
	task := storedTask(r)
	markCompleted(&task)
	task.Checks = []Check{{Name: "unit", ExitCode: 1, Output: "untrusted data"}}
	p := d.cfg.Projects[r.Project]
	p.AutoRepairRounds = 2
	d.cfg.Projects[r.Project] = p
	require.NotContains(t, p.repairFeedback(task), "untrusted data")
	task.Files = nil
	require.Contains(t, p.repairFeedback(task), "NO changed files")
	task.Files = []string{"code.txt"}
	require.NotContains(t, p.repairFeedback(task), "NO changed files")
	for _, modify := range []func(*Task){
		func(v *Task) { v.ChecksOnly = true },
		func(v *Task) { v.Request.Version = 1 },
		func(v *Task) { v.Round = 2 },
		func(v *Task) { v.Report = nil },
		func(v *Task) { v.Report = &format.Result{Outcome: "blocked"} },
		func(v *Task) { v.Checks = []Check{{Name: "unit", ExitCode: -1}} },
		func(v *Task) { v.Checks = []Check{{Name: "unit", ExitCode: 127}} },
		func(v *Task) { v.Checks = nil },
	} {
		candidate := task
		modify(&candidate)
		_, retry, err := d.repair(candidate, errChecksFailed)
		require.NoError(t, err)
		require.False(t, retry)
	}
	_, retry, err := d.repair(task, context.Canceled)
	require.NoError(t, err)
	require.False(t, retry)
}

func TestValidationPolicyBinding(t *testing.T) {
	d, r := fixture(t)
	p := d.cfg.Projects[r.Project]
	old := binding(p)
	p.AutoRepairRounds = 1
	require.Equal(t, old, binding(p))
	p.ValidationChecks = map[string]ValidationCheck{"edge": {CheckConfig: config.CheckConfig{Command: "true"}}}
	require.NotEqual(t, old, binding(p))
	for _, bad := range []ValidationCheck{
		{CheckConfig: config.CheckConfig{Command: " "}},
		{CheckConfig: config.CheckConfig{Command: "true", Timeout: 600001}},
		{CheckConfig: config.CheckConfig{Command: "true"}, Hint: "Bearer abcdefghijklmnopqrstuvwxyz"},
	} {
		p.ValidationChecks["edge"] = bad
		require.Error(t, p.validate(r.Project, d.cfg.State))
	}
}

func TestDelegatedChecksAvoidPythonArtifacts(t *testing.T) {
	if err := shell.SandboxProblem(); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "app.py"), []byte("answer=42"), 0600))
	result := check(t.Context(), dir, "test", "python3 -c 'import app; assert app.answer==42'", 5*time.Second)
	require.True(t, result.Passed, result)
	require.NoDirExists(t, filepath.Join(dir, "__pycache__"))
}

func TestWorkerPromptKeepsHostChecksOutOfToolList(t *testing.T) {
	d, r := fixture(t)
	p := d.cfg.Projects[r.Project]
	p.ValidationChecks = map[string]ValidationCheck{"private_probe": {CheckConfig: config.CheckConfig{Command: "bash hidden.sh"}, Hint: "Check empty input"}}
	r.Version = 2
	r.Acceptance = append(r.Acceptance, "accept empty")
	r.CriterionChecks = map[string][]string{"REQ-001": {"unit", "private_probe"}, "REQ-002": {"private_probe"}}
	task := storedTask(r)
	task.Checks = []Check{{Name: "private_probe", Independent: true, ExitCode: 1}}
	task.Feedback = p.repairFeedback(task)
	proof := task.proof()
	text := prompt(task, p)
	require.Contains(t, text, "Check empty input")
	require.Contains(t, text, "unit")
	require.Contains(t, text, "REQ-002")
	require.NotContains(t, text, "private_probe")
	require.NotContains(t, text, "hidden.sh")
	require.Contains(t, string(reviewBody(task, "fixture", "diff")), "private_probe")
	require.Equal(t, proof, task.proof())
}
