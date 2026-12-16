package delegation

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/format"
	"github.com/raulaguila/opcode/internal/llm/tools/shell"
	"github.com/raulaguila/opcode/internal/localstate"
	"github.com/stretchr/testify/require"
)

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(t.Context(), dir, args...)
	require.NoError(t, err)
	return strings.TrimSpace(out)
}
func fixture(t *testing.T) (*Service, Request) {
	t.Helper()
	root, base := t.TempDir(), t.TempDir()
	runGit(t, root, "init", "-q", "-b", "main")
	for name, body := range map[string]string{"code.txt": "base\n", ".env": "not for display", "*.txt": "literal"} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0600))
	}
	require.NoError(t, os.Symlink("code.txt", filepath.Join(root, "link")))
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-qm", "start")
	agent := filepath.Join(base, "agent.json")
	require.NoError(t, os.WriteFile(agent, []byte(`{"agents":{"coder":{"model":"local.fixture"}},"security":{"sandbox":"none"},"runtime":{"checkpoints":true}}`), 0600))
	c := Config{State: filepath.Join(base, "tasks"), Agent: agent, Projects: map[string]Project{"demo": {Root: root, Publish: true, Checks: map[string]config.CheckConfig{"unit": {Command: "grep -q reviewed code.txt"}}}}}
	d, err := New(t.Context(), c)
	require.NoError(t, err)
	t.Cleanup(d.Close)
	require.NotContains(t, d.agent, "security")
	require.NotContains(t, d.agent, "runtime")
	return d, Request{Project: "demo", RequestID: "one", Base: runGit(t, root, "rev-parse", "HEAD"), Objective: "Update code", Plan: []string{"edit code"}, Targets: []string{"code.txt"}, Acceptance: []string{"text reviewed"}}
}
func waitTask(t *testing.T, d *Service, id string) Task {
	t.Helper()
	var task Task
	require.Eventually(t, func() bool {
		var err error
		task, err = d.get(id)
		return err == nil && task.State != "queued" && task.State != "running"
	}, 15*time.Second, 10*time.Millisecond)
	return task
}
func TestDelegateReviewAndPublish(t *testing.T) {
	if err := shell.SandboxProblem(); err != nil {
		t.Skip(err)
	}
	d, r := fixture(t)
	ctx := t.Context()
	root := d.cfg.Projects["demo"].Root
	remote := t.TempDir()
	runGit(t, remote, "init", "--bare", "-q")
	runGit(t, root, "remote", "add", "origin", remote)
	require.NoError(t, os.WriteFile(filepath.Join(root, "code.txt"), []byte("local work"), 0600))
	runGit(t, root, "add", "code.txt")
	d.runAgent = func(_ context.Context, task Task) (*format.Result, error) {
		body := "first\n"
		if task.Round == 2 && task.Feedback == "fix" && task.Session == "session" && task.Report == nil {
			body = "reviewed\n"
		}
		err := os.WriteFile(filepath.Join(d.tree(task.ID), "code.txt"), []byte(body), 0600)
		return &format.Result{SessionID: "session", Outcome: "completed"}, err
	}
	out, err := d.create(ctx, r)
	require.NoError(t, err)
	id := out.(Status).ID
	again, err := d.create(ctx, r)
	require.NoError(t, err)
	require.Equal(t, id, again.(Status).ID)
	r.Objective = "different"
	_, err = d.create(ctx, r)
	require.ErrorContains(t, err, "already used")
	first := waitTask(t, d, id)
	require.Equal(t, "failed", first.State, first)
	require.False(t, first.Checks[0].Passed)
	require.Error(t, Approve(ctx, d.cfg, id, "commit", first.Revision))
	_, err = d.revise(ctx, changesArg{id, r.Base, "fix"})
	require.Error(t, err)
	_, err = d.revise(ctx, changesArg{id, first.Revision, "fix"})
	require.NoError(t, err)
	revised := waitTask(t, d, id)
	require.Equal(t, "review", revised.State, revised)
	require.NotEqual(t, first.Revision, revised.Revision)
	diff, err := d.diff(ctx, diffArg{ID: id})
	require.NoError(t, err)
	require.Contains(t, diff.(map[string]any)["text"], "+reviewed")
	revision := revisionArg{id, revised.Revision}
	_, err = d.recheck(ctx, revision)
	require.NoError(t, err)
	require.Equal(t, "review", waitTask(t, d, id).State)
	_, err = d.commit(ctx, revision)
	require.ErrorContains(t, err, "approval required")
	require.NoError(t, Approve(ctx, d.cfg, id, "commit", revision.Revision))
	committed, err := d.commit(ctx, revision)
	require.NoError(t, err)
	sha := committed.(Status).Commit
	require.Equal(t, "reviewed", runGit(t, root, "show", sha+":code.txt"))
	require.Equal(t, "local work", runGit(t, root, "show", ":code.txt"))
	require.Equal(t, r.Base, runGit(t, root, "rev-parse", "HEAD"))
	_, err = d.push(ctx, revisionArg{id, sha})
	require.ErrorContains(t, err, "approval required")
	require.NoError(t, Approve(ctx, d.cfg, id, "push", sha))
	_, err = d.push(ctx, revisionArg{id, sha})
	require.NoError(t, err)
	require.Equal(t, sha, runGit(t, remote, "rev-parse", "refs/heads/"+revised.Branch))
	_, err = d.push(ctx, revisionArg{id, sha})
	require.Error(t, err)
}
func TestProjectReadsAndContract(t *testing.T) {
	d, r := fixture(t)
	ctx := t.Context()
	page, err := d.inspect(ctx, pageArg{Project: "demo"})
	require.NoError(t, err)
	require.Equal(t, []string{"*.txt", "code.txt"}, page.(map[string]any)["files"])
	for _, name := range []string{"../foo", ".git/config", "link", ".env", "/etc/passwd", "a/../code.txt"} {
		_, err = d.read(ctx, fileArg{Project: "demo", Path: name})
		require.Error(t, err, name)
	}
	_, err = d.read(ctx, fileArg{Project: "other", Path: "code.txt"})
	require.Error(t, err)
	file, err := d.read(ctx, fileArg{Project: "demo", Path: "*.txt"})
	require.NoError(t, err)
	require.Equal(t, "literal", file.(map[string]any)["text"])
	for _, change := range []func(*Request){
		func(r *Request) { r.Targets = []string{".env"} },
		func(r *Request) { r.Project = "other" },
		func(r *Request) { r.Plan = nil },
		func(r *Request) { r.Base = strings.Repeat("0", 40) },
		func(r *Request) { r.Acceptance = nil },
	} {
		bad := r
		change(&bad)
		_, err = d.create(ctx, bad)
		require.Error(t, err)
	}
	require.Empty(t, d.tasks)
}
func TestCancellationAndRestore(t *testing.T) {
	d, r := fixture(t)
	entered := make(chan struct{})
	d.runAgent = func(ctx context.Context, _ Task) (*format.Result, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	out, err := d.create(t.Context(), r)
	require.NoError(t, err)
	id := out.(Status).ID
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not start")
	}
	_, err = d.cancelTask(t.Context(), taskArg{id})
	require.NoError(t, err)
	task := waitTask(t, d, id)
	require.Equal(t, "cancelled", task.State)
	d.Close()
	task.State = "running"
	require.NoError(t, d.save(task))
	recovered, err := New(t.Context(), d.cfg)
	require.NoError(t, err)
	defer recovered.Close()
	got, err := recovered.get(id)
	require.NoError(t, err)
	require.Equal(t, "interrupted", got.State)
	require.Empty(t, recovered.jobs)
}

func TestStaleApprovalCannotPublish(t *testing.T) {
	d, r := fixture(t)
	ctx := t.Context()
	id := "0fbabf54-4a80-4a7a-9423-6d630ac00cdd"
	task := Task{Status: Status{ID: id, Project: "demo", State: "review", Round: 1, Branch: "opcode/" + id}, Request: r, Checks: []Check{{Name: "unit", Passed: true}}}
	require.NoError(t, os.MkdirAll(d.dir(id), 0700))
	require.NoError(t, d.checkout(ctx, task))
	path := filepath.Join(d.tree(id), "code.txt")
	require.NoError(t, os.WriteFile(path, []byte("approved"), 0600))
	var err error
	task.Revision, task.Files, err = d.snapshot(ctx, task)
	require.NoError(t, err)
	markCompleted(&task)
	require.NoError(t, d.save(task))
	require.NoError(t, Approve(ctx, d.cfg, id, "commit", task.Revision))
	require.NoError(t, os.WriteFile(path, []byte("changed"), 0600))
	_, err = d.commit(ctx, revisionArg{id, task.Revision})
	require.ErrorContains(t, err, "changed")
	_, err = d.commit(ctx, revisionArg{id, task.Revision})
	require.ErrorContains(t, err, "approval required")
	require.NoError(t, os.WriteFile(filepath.Join(d.tree(id), ".env"), []byte("hidden"), 0600))
	_, _, err = d.snapshot(ctx, task)
	require.Error(t, err)
}

func TestPreflightRefusesFiltersAndPrivateStaging(t *testing.T) {
	d, _ := fixture(t)
	root := d.cfg.Projects["demo"].Root
	runGit(t, root, "config", "filter.local.smudge", "cat")
	require.ErrorContains(t, checkGitConfig(t.Context(), root), "without Git filters")
	runGit(t, root, "config", "--unset", "filter.local.smudge")
	require.NoError(t, os.WriteFile(filepath.Join(root, ".env"), []byte("do not stage"), 0600))
	require.ErrorContains(t, inspectEdits(t.Context(), root, exclusions{}, Project{}), "private path")
	require.Equal(t, "not for display", runGit(t, root, "show", ":.env"))
}

func TestServerConfiguration(t *testing.T) {
	d, _ := fixture(t)
	path := filepath.Join(t.TempDir(), "server.json")
	require.NoError(t, localstate.Write(path, d.cfg, 1<<20))
	cfg, err := Load(path)
	require.NoError(t, err)
	require.Equal(t, d.cfg, cfg)
	bad := cfg
	bad.Agent = filepath.Join(cfg.Projects["demo"].Root, "agent.json")
	require.Error(t, bad.validate())
	cfg.State = filepath.Join(cfg.Projects["demo"].Root, "state")
	require.Error(t, cfg.validate())
	require.NoError(t, os.WriteFile(path, []byte(`{"unknown":true}`), 0600))
	_, err = Load(path)
	require.Error(t, err)
	for _, file := range []string{"mcp-server.json", "mcp-remote.json"} {
		data, err := os.ReadFile(filepath.Join("../../examples", file))
		require.NoError(t, err)
		data = []byte(strings.ReplaceAll(string(data), "/srv/opcode/repos/demo", d.cfg.Projects["demo"].Root))
		require.NoError(t, os.WriteFile(path, data, 0600))
		cfg, err = Load(path)
		require.NoError(t, err)
		if cfg.OAuth != nil {
			require.NoError(t, cfg.OAuth.validate())
		}
	}
}

func TestIncludeLocalAndApply(t *testing.T) {
	d, r := fixture(t)
	ctx := t.Context()
	p := d.cfg.Projects[r.Project]
	p.IncludeLocal = true
	require.Error(t, p.validate(r.Project, d.cfg.State))
	p.Publish = false
	d.cfg.Projects[r.Project] = p
	write := func(name, body string) {
		require.NoError(t, os.WriteFile(filepath.Join(p.Root, name), []byte(body), 0600))
	}
	write("code.txt", "staged\n")
	runGit(t, p.Root, "add", "code.txt")
	write("code.txt", "working\n")
	write(".gitignore", "ignored\n")
	write("ignored", "invisible")
	write(".env", "hidden")
	write("new file", "local\n")
	require.NoError(t, os.Remove(filepath.Join(p.Root, "*.txt")))
	base, err := projectBase(ctx, p)
	require.NoError(t, err)
	require.NotEqual(t, r.Base, base)
	same, err := projectBase(ctx, p)
	require.NoError(t, err)
	require.Equal(t, base, same)
	require.Equal(t, "working", runGit(t, p.Root, "show", base+":code.txt"))
	require.Equal(t, "local", runGit(t, p.Root, "show", base+":new file"))
	require.Equal(t, "not for display", runGit(t, p.Root, "show", base+":.env"))
	require.Empty(t, runGit(t, p.Root, "ls-tree", base, "--", "ignored", "*.txt"))
	require.Equal(t, r.Base, runGit(t, p.Root, "rev-parse", "HEAD"))
	require.Equal(t, "staged", runGit(t, p.Root, "show", ":code.txt"))
	r.Base = base
	id := "0fbabf54-4a80-4a7a-9423-6d630ac00cdd"
	task := Task{Status: Status{ID: id, Project: r.Project, State: "review", Round: 1}, Request: r, Checks: []Check{{Name: "unit", Passed: true}}}
	require.NoError(t, d.checkout(ctx, task))
	require.NoError(t, os.WriteFile(filepath.Join(d.tree(id), "code.txt"), []byte("reviewed\n"), 0600))
	task.Revision, task.Files, err = d.snapshot(ctx, task)
	require.NoError(t, err)
	require.Equal(t, []string{"code.txt"}, task.Files)
	markCompleted(&task)
	require.NoError(t, d.save(task))
	require.NoError(t, ApplyLocal(ctx, d.cfg, id, task.Revision, true))
	write("new file", "concurrent edit")
	require.Error(t, ApplyLocal(ctx, d.cfg, id, task.Revision, false))
	write("new file", "local\n")
	require.NoError(t, ApplyLocal(ctx, d.cfg, id, task.Revision, false))
	data, err := os.ReadFile(filepath.Join(p.Root, "code.txt"))
	require.NoError(t, err)
	require.Equal(t, "reviewed\n", string(data))
	require.Equal(t, "staged", runGit(t, p.Root, "show", ":code.txt"))
	require.Error(t, ApplyLocal(ctx, d.cfg, id, task.Revision, false))
}
