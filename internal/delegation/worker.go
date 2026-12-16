package delegation

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/format"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/llm/tools/shell"
	"github.com/raulaguila/opcode/internal/localstate"
)

func (d *Service) perform(ctx context.Context, t *Task, checksOnly bool) error {
	if err := d.checkout(ctx, *t); err != nil {
		return err
	}
	if t.Revision != "" {
		current, _, err := d.snapshot(ctx, *t)
		if err != nil || current != t.Revision {
			return fmt.Errorf("worktree drift; inspect locally")
		}
	}
	var agentErr error
	if !checksOnly {
		report, err := d.runAgent(ctx, *t)
		t.Report = report
		agentErr = err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	revision, files, err := d.snapshot(ctx, *t)
	if err != nil {
		return err
	}
	t.Revision, t.Files = revision, files
	if agentErr != nil {
		return agentErr
	}
	if err := d.verify(ctx, t); err != nil {
		return err
	}
	t.State = "needs_changes"
	if t.Report != nil && t.Report.Outcome == "completed" && len(files) > 0 {
		if name := d.cfg.Projects[t.Project].Reviewer; name != "" {
			if err := d.review(ctx, t, name); err != nil {
				return err
			}
			if !t.Peer.Accepted {
				return nil
			}
		}
		t.State = "review"
	}
	return nil
}

func (d *Service) verify(ctx context.Context, t *Task) error {
	p := d.cfg.Projects[t.Project]
	passed := true
	for _, name := range slices.Sorted(maps.Keys(p.Checks)) {
		c := p.Checks[name]
		if c.Timeout == 0 {
			c.Timeout = 60000
		}
		result := check(ctx, d.tree(t.ID), name, c.Command, time.Duration(c.Timeout)*time.Millisecond)
		t.Checks = append(t.Checks, result)
		passed = passed && result.Passed
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	after, files, err := d.snapshot(ctx, *t)
	if err != nil {
		return err
	}
	if after != t.Revision {
		t.Revision, t.Files = after, files
		t.Checks = nil
		return fmt.Errorf("checks changed the revision; review and rerun checks")
	}
	if !passed {
		return fmt.Errorf("mandatory checks failed")
	}
	return nil
}

func check(ctx context.Context, dir, name, command string, timeout time.Duration) Check {
	start := time.Now()
	result := Check{Name: name}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd, err := shell.Command(ctx, dir, command)
	if err != nil {
		result.Output = "cannot start isolated check; verify Bubblewrap"
		return result
	}
	buf := &shell.Buffer{Limit: 8192}
	cmd.Stdout, cmd.Stderr = buf, buf
	result.Passed = cmd.Run() == nil && ctx.Err() == nil
	result.Duration = time.Since(start).Milliseconds()
	out, _ := buf.Snapshot()
	result.Output = tools.RedactCredentials(out)
	if ctx.Err() != nil {
		result.Output += "\n" + ctx.Err().Error()
	}
	return result
}

// Run the existing CLI in its own process. Provider registries, session IDs
// and the singleton configuration must never bleed between worktrees.
func (d *Service) execute(ctx context.Context, t Task) (*format.Result, error) {
	home := filepath.Join(d.dir(t.ID), "home")
	cfg := map[string]any{
		"data":     map[string]string{"directory": filepath.Join(d.dir(t.ID), "data")},
		"security": map[string]any{"sandbox": "bubblewrap", "allowedDomains": []string{}},
		"checks":   d.cfg.Projects[t.Project].Checks,
	}
	for k, v := range d.agent {
		cfg[k] = v
	}
	if t.Model != "" {
		agents, err := selectModel(d.agent, t.Model)
		if err != nil {
			return nil, err
		}
		cfg["agents"] = agents
	}
	if err := localstate.Write(filepath.Join(home, ".opcode", "config.json"), cfg, 4<<20); err != nil {
		return nil, fmt.Errorf("cannot prepare worker settings")
	}
	bin, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("cannot locate Opcode binary")
	}
	cmd := exec.CommandContext(ctx, bin, d.arguments(t)...)
	cmd.Dir = d.tree(t.ID)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "OPCODE_DELEGATED_WORKER=1", "LANG=C.UTF-8"}
	for _, key := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY"} {
		if value := os.Getenv(key); value != "" {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.Stdin = strings.NewReader(prompt(t) + "\nProject notes: " + d.cfg.Projects[t.Project].Memory)
	out := &limited{max: 1 << 20}
	cmd.Stdout = out
	cmd.WaitDelay = 3 * time.Second
	runErr := cmd.Run()
	var report format.Result
	if out.overflow || json.Unmarshal(out.buf.Bytes(), &report) != nil || report.Version != format.ResultVersion {
		return nil, fmt.Errorf("agent did not return a valid bounded report")
	}
	redact := func(s string) string {
		return tools.RedactCredentials(strings.ReplaceAll(s, d.dir(t.ID), "<task>"))
	}
	report.Response = redact(report.Response)
	report.Summary = redact(report.Summary)
	report.Error = redact(report.Error)
	for i, path := range report.FilesChanged {
		report.FilesChanged[i] = redact(strings.TrimPrefix(path, d.tree(t.ID)+"/"))
	}
	if runErr != nil && report.Outcome != "partial" && report.Outcome != "blocked" {
		return &report, fmt.Errorf("agent stopped: %s", report.Outcome)
	}
	return &report, nil
}

func (d *Service) arguments(t Task) []string {
	args := []string{"-q", "-f", "json", "--approval", "sandbox", "--mode", "execute", "--task-kind", "change", "--max-seconds", strconv.Itoa(d.cfg.Timeout), "--max-steps", strconv.Itoa(d.cfg.MaxSteps), "--max-cost", strconv.FormatFloat(d.cfg.MaxCost, 'g', -1, 64)}
	if t.Report != nil && t.Report.SessionID != "" {
		args = append(args, "--resume="+t.Report.SessionID)
	}
	for _, s := range t.Request.Targets {
		args = append(args, "--target="+s)
	}
	for _, s := range t.Request.Acceptance {
		args = append(args, "--accept="+s)
	}
	for _, s := range slices.Sorted(maps.Keys(d.cfg.Projects[t.Project].Checks)) {
		args = append(args, "--check="+s)
	}
	return args
}
func prompt(t Task) string {
	body, _ := json.Marshal(t.Request)
	return "Implement this coding task in the current worktree. Respect the supplied acceptance criteria. Run the named checks. Leave changes for independent review. Do not commit or publish.\n" + string(body) + "\nReview feedback: " + t.Feedback
}
