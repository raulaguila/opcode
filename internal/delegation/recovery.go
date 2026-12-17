package delegation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/localstate"
)

// Persist progress before crossing a boundary. Never replay agent edits on restart.
func (d *Service) checkpoint(t *Task, step string) error {
	t.Step = step
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.save(*t)
}

// Resume requires exclusive ownership of state and an operator-provided tree.
func Resume(ctx context.Context, c Config, id, revision string) (Status, error) {
	d, err := New(ctx, c)
	if err != nil {
		return Status{}, err
	}
	defer d.Close()
	if _, err = d.resume(ctx, revisionArg{id, revision}); err != nil {
		return Status{}, err
	}
	for {
		d.mu.Lock()
		s, active := d.tasks[id], d.jobs[id] != nil
		d.mu.Unlock()
		if !active {
			return s, nil
		}
		select {
		case <-ctx.Done():
			return Status{}, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// Cleanup is offline. No forced removal, recursive deletion or branch pruning.
// Keep all receipts and skip tasks with local or ignored changes.
func Cleanup(ctx context.Context, c Config, age time.Duration, execute bool) ([]string, error) {
	if age < 24*time.Hour {
		return nil, fmt.Errorf("minimum retention is 24h")
	}
	release, err := prepareState(c.State)
	if err != nil {
		return nil, err
	}
	defer release()
	entries, err := os.ReadDir(c.State)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, entry := range entries {
		if !entry.IsDir() || !validID(entry.Name()) {
			continue
		}
		dir := filepath.Join(c.State, entry.Name())
		var r record
		if localstate.Read(filepath.Join(dir, "task.json"), 4<<20, &r) != nil || !r.validMetadata(entry.Name()) || r.Updated.IsZero() || time.Since(r.Updated) < age {
			continue
		}
		p, ok := c.Projects[r.Project]
		tree := filepath.Join(dir, "work")
		if !ok || !r.matches(p) || !cleanable(ctx, tree, r.Task, p) {
			continue
		}
		if execute {
			if _, err := git(ctx, p.Root, "worktree", "remove", "--", tree); err != nil {
				return ids, err
			}
		}
		ids = append(ids, r.ID)
	}
	return ids, ctx.Err()
}
func cleanable(ctx context.Context, tree string, t Task, p Project) bool {
	if t.State != "pushed" && t.State != "cancelled" && t.State != "failed" {
		return false
	}
	path, err := filepath.EvalSymlinks(tree)
	if err != nil || path != tree {
		return false
	}
	sha, err := head(ctx, tree)
	if err != nil || sha != t.Request.Base && sha != t.Commit {
		return false
	}
	if sha == t.Commit {
		ref, err := git(ctx, p.Root, "rev-parse", "--verify", "refs/heads/opcode/"+t.ID)
		if err != nil || strings.TrimSpace(ref) != sha {
			return false
		}
	}
	r, err := t.rules(p)
	if err != nil || auditWorkspace(tree, r) != nil {
		return false
	}
	raw, err := git(ctx, tree, "status", "--porcelain", "--ignored", "--untracked-files=all", "-z")
	return err == nil && raw == ""
}

// Local metadata queries are retryable. Never blindly repeat writes or inference.
func retryMetadata(ctx context.Context, query func() error) error {
	var err error
	for _, delay := range []time.Duration{0, 150 * time.Millisecond, 450 * time.Millisecond} {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		if err = query(); err == nil {
			return nil
		}
	}
	return err
}

// InspectInterrupted takes the same state lock and uses the same inspection as the panel.
func InspectInterrupted(ctx context.Context, c Config, id string) (map[string]string, error) {
	d, err := New(ctx, c)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return d.inspectInterrupted(ctx, id)
}

// A commit intent is local evidence of an approved operation, never a push
// ticket. Only the exact reviewed task may adopt a completed Git transaction.
type commitIntent struct {
	Commit, Evidence, Binding string
	Updated                   time.Time
}

func (d *Service) intentPath(id string) string {
	return filepath.Join(d.dir(id), "commit.pending")
}

func (d *Service) blockPublication(id string) {
	status := d.tasks[id]
	status.State = "archived"
	status.Error = "commit outcome unknown; restart to reconcile Git before proceeding"
	d.tasks[id] = status
}

func (d *Service) reconcileCommit(t *Task, p Project) error {
	path := d.intentPath(t.ID)
	var intent commitIntent
	err := localstate.Read(path, 16384, &intent)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !intent.matches(*t, p) || !d.commitMatches(*t, p, intent.Commit) {
		t.State = "archived"
		t.Error = "commit outcome uncertain; manual recovery required"
		return nil
	}
	t.State, t.Commit, t.Updated = "committed", intent.Commit, time.Now().UTC()
	if err := d.persist(*t, false); err != nil {
		return err
	}
	_ = os.Remove(path)
	return nil
}

func (i commitIntent) matches(t Task, p Project) bool {
	return i.Binding == binding(p) && i.Updated.Equal(t.Updated) && i.Evidence == t.Evidence &&
		oidPattern.MatchString(i.Commit) && t.Branch == "opcode/"+t.ID && t.Commit == "" &&
		t.verified(p, t.Revision) && t.checkPaths(p, t.Files) == nil
}

func (d *Service) commitMatches(t Task, p Project, commit string) bool {
	ctx, cancel := context.WithTimeout(d.ctx, 10*time.Second)
	defer cancel()
	sha, err := head(ctx, d.tree(t.ID))
	if err != nil || sha != commit {
		return false
	}
	ref, err := git(ctx, p.Root, "rev-parse", "--verify", "refs/heads/"+t.Branch)
	if err != nil || strings.TrimSpace(ref) != commit {
		return false
	}
	details, err := git(ctx, p.Root, "show", "-s", "--format=%T %P", commit)
	return err == nil && strings.TrimSpace(details) == t.Revision+" "+t.Request.Base
}
