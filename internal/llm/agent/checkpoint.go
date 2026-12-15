package agent

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/logging"
	"github.com/raulaguila/opcode/internal/pubsub"
	"github.com/raulaguila/opcode/internal/workflow"
)

// checkpoint commits the task's files when plan steps finish, with
// runtime.checkpoints on: an unattended run leaves one commit per step, never
// on the default branch, so a bad run is dropped whole and a good one becomes
// a pull request. It never fails the run; a refusal (a hook, no repository)
// is logged.
func (a *agent) checkpoint(ctx context.Context, session string, before []workflow.Step) {
	cfg := config.Get()
	if cfg == nil || !cfg.Runtime.Checkpoints || a.workflow == nil {
		return
	}
	task, err := a.workflow.Get(ctx, session)
	if err != nil || len(task.FileChanges) == 0 {
		return
	}
	var finished []string
	for _, step := range task.Steps {
		was := slices.IndexFunc(before, func(old workflow.Step) bool { return old.Title == step.Title })
		if step.Status == "completed" && (was < 0 || before[was].Status != "completed") {
			finished = append(finished, step.Title)
		}
	}
	if len(finished) == 0 {
		return
	}
	var files []string
	for _, change := range task.FileChanges {
		if change.Before != change.After {
			files = append(files, change.Path)
		}
	}
	if len(files) == 0 {
		return
	}
	if err := tools.VerifyFileReceipts(ctx, task.FileChanges); err != nil {
		logging.Warn("checkpoint skipped after file changes", "error", err)
		return
	}
	message := "opcode: " + strings.Join(finished, "; ")
	if err := commitCheckpoint(ctx, config.WorkingDirectory(), task.Objective, session, message, files); err != nil {
		logging.Warn("checkpoint commit skipped", "error", err)
		return
	}
	a.Publish(pubsub.UpdatedEvent, AgentEvent{Type: AgentEventTypeInstructions, SessionID: session, Progress: "Checkpoint committed: " + message})
}

func commitCheckpoint(ctx context.Context, root, objective, session, message string, files []string) error {
	if len(files) == 0 {
		return nil
	}
	git := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"--literal-pathspecs"}, args...)...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
		}
		return strings.TrimSpace(string(out)), nil
	}
	branch, err := git("branch", "--show-current")
	if err != nil {
		return err
	}
	if branch == "" {
		return fmt.Errorf("detached HEAD: no branch to commit to")
	}
	// A path-limited commit takes the worktree version of each named file.
	// Never replace a user's staged (possibly partial) version of a task file.
	if _, err := git(append([]string{"diff", "--cached", "--quiet", "--"}, files...)...); err != nil {
		return fmt.Errorf("task files must have a clean index: %w", err)
	}
	if changes, err := git(append([]string{"status", "--porcelain", "--untracked-files=all", "--"}, files...)...); err != nil || changes == "" {
		return err
	}
	if protectedBranch(branch, git) {
		// switch -c carries the working tree along: nothing of the user's is lost.
		if _, err := git("switch", "-c", checkpointBranch(objective, session)); err != nil {
			return err
		}
	}
	// --only also needs new files to be known to Git. Keep their content and
	// any deletions out of the real index until the commit succeeds.
	if _, err := git(append([]string{"add", "--intent-to-add", "--ignore-removal", "--"}, files...)...); err != nil {
		return err
	}
	_, err = git(append([]string{"commit", "--only", "-m", message, "--"}, files...)...)
	return err
}

// protectedBranch: the remote's default branch, or main/master, which the
// agent never commits to.
func protectedBranch(branch string, git func(...string) (string, error)) bool {
	if branch == "main" || branch == "master" {
		return true
	}
	head, err := git("symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	return err == nil && strings.TrimPrefix(head, "origin/") == branch
}

var unsafeRef = regexp.MustCompile(`[^a-z0-9]+`)

func checkpointBranch(objective, session string) string {
	slug := strings.Trim(unsafeRef.ReplaceAllString(strings.ToLower(objective), "-"), "-")
	if len(slug) > 40 {
		slug = strings.Trim(slug[:40], "-")
	}
	if slug == "" {
		slug = "task"
	}
	return "opcode/" + slug + "-" + session[:min(8, len(session))]
}
