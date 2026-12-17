package delegation

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/localstate"
)

// A local operator authorizes a specific reviewed tree or commit. No MCP
// method can mint approvals. Any task transition invalidates previous tickets.
type ticket struct {
	Revision    string
	Updated     time.Time
	Expires     time.Time
	Destination string
	Binding     string
}

func Approve(ctx context.Context, c Config, id, action, revision string) error {
	if !validID(id) || !oidPattern.MatchString(revision) || (action != "commit" && action != "push") {
		return fmt.Errorf("invalid task, action or revision")
	}
	dir := filepath.Join(c.State, id)
	var r record
	if err := localstate.Read(filepath.Join(dir, "task.json"), 4<<20, &r); err != nil {
		return err
	}
	p, ok := c.Projects[r.Project]
	if !ok || !p.Publish || !r.validMetadata(id) || !r.matches(p) {
		return fmt.Errorf("project does not permit publication")
	}
	dest, err := publication(ctx, p, r.Task, action, revision)
	if err != nil {
		return err
	}
	auth := ticket{revision, r.Updated, time.Now().Add(10 * time.Minute), dest, r.Binding}
	return localstate.Write(filepath.Join(dir, action+".approval"), auth, 16384)
}

func publication(ctx context.Context, p Project, t Task, action, revision string) (string, error) {
	if err := t.checkPaths(p, t.Files); err != nil {
		return "", err
	}
	if !p.Publish {
		return "", fmt.Errorf("publication disabled")
	}
	if action == "commit" {
		if !t.verified(p, revision) {
			return "", fmt.Errorf("requires a verified review revision")
		}
		return t.Branch, nil
	}
	if t.State != "committed" || t.Commit != revision {
		return "", fmt.Errorf("requires the task commit SHA")
	}
	remote, err := git(ctx, p.Root, "remote", "get-url", "--push", "--all", "origin")
	remote = strings.TrimSuffix(remote, "\n")
	if err != nil || remote == "" || strings.ContainsAny(remote, "\r\n") {
		return "", fmt.Errorf("origin must have exactly one push URL")
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(remote))), nil
}

func (d *Service) commit(ctx context.Context, a revisionArg) (any, error) {
	return d.publish(ctx, a, "commit")
}
func (d *Service) push(ctx context.Context, a revisionArg) (any, error) {
	return d.publish(ctx, a, "push")
}
func (d *Service) publish(ctx context.Context, a revisionArg, action string) (any, error) {
	d.mu.Lock()
	t, loadErr := d.load(a.ID)
	if loadErr != nil || t.State == "archived" || d.jobs[a.ID] != nil || d.ctx.Err() != nil {
		d.mu.Unlock()
		return nil, fmt.Errorf("unknown or busy task")
	}
	d.jobs[a.ID] = func() {}
	d.wg.Add(1)
	d.mu.Unlock()
	defer func() { d.mu.Lock(); delete(d.jobs, a.ID); d.mu.Unlock(); d.wg.Done() }()
	p := d.cfg.Projects[t.Project]
	dest, err := publication(ctx, p, t, action, a.Revision)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(d.dir(a.ID), action+".approval")
	var auth ticket
	if localstate.Read(path, 16384, &auth) != nil || auth.Binding != binding(p) || auth.Revision != a.Revision || !auth.Updated.Equal(t.Updated) || auth.Destination != dest || !time.Now().Before(auth.Expires) {
		return nil, fmt.Errorf("local operator approval required for this %s and revision", action)
	}
	if err := os.Remove(path); err != nil {
		return nil, fmt.Errorf("cannot consume approval")
	}
	if action == "commit" {
		if err := d.commitTree(ctx, &t); err != nil {
			return nil, err
		}
	} else {
		if _, err := git(ctx, p.Root, "push", "--no-follow-tags", "origin", t.Commit+":refs/heads/"+t.Branch); err != nil {
			return nil, err
		}
		t.State = "pushed"
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.save(t); err != nil {
		if action == "commit" {
			d.blockPublication(t.ID)
		}
		return nil, err
	}
	if action == "commit" {
		_ = os.Remove(d.intentPath(t.ID))
	}
	return d.tasks[t.ID], nil
}
func (d *Service) commitTree(ctx context.Context, t *Task) error {
	revision, _, err := d.snapshot(ctx, *t)
	if err != nil || revision != t.Revision {
		return fmt.Errorf("worktree changed after review")
	}
	dir := d.tree(t.ID)
	sha, err := git(ctx, dir, "commit-tree", revision, "-p", t.Request.Base, "-m", "opcode: "+t.Request.Objective)
	if err != nil {
		return err
	}
	t.Commit = strings.TrimSpace(sha)
	if t.Branch != "opcode/"+t.ID || !validID(t.ID) {
		return fmt.Errorf("invalid task branch")
	}
	intent := commitIntent{Commit: t.Commit, Evidence: t.Evidence, Binding: binding(d.cfg.Projects[t.Project]), Updated: t.Updated}
	if err := localstate.Write(d.intentPath(t.ID), intent, 16384); err != nil {
		return err
	}
	// Advance only the detached HEAD and task branch, in one transaction.
	updates := fmt.Sprintf("create refs/heads/%s %s\nupdate HEAD %s %s\n", t.Branch, t.Commit, t.Commit, t.Request.Base)
	if _, err = gitInput(ctx, dir, "", updates, "update-ref", "--no-deref", "--stdin"); err != nil {
		// A cancellation can arrive after Git has already committed the refs.
		d.mu.Lock()
		d.blockPublication(t.ID)
		d.mu.Unlock()
		return err
	}
	t.State = "committed"
	return nil
}
