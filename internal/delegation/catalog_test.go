package delegation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/localstate"
	"github.com/stretchr/testify/require"
)

func storedTask(r Request) Task {
	t := Task{Status: Status{ID: uuid.NewString(), Project: r.Project, State: "review", Round: 1, Revision: r.Base}, Request: r, Checks: []Check{{Name: "unit", Passed: true}}}
	markCompleted(&t)
	return t
}
func TestCatalogRecoveryAndBinding(t *testing.T) {
	d, r := fixture(t)
	task := storedTask(r)
	require.NoError(t, d.save(task))
	broken := r
	broken.RequestID = "broken"
	bad := storedTask(broken)
	require.NoError(t, d.save(bad))
	mismatch := uuid.NewString()
	require.NoError(t, localstate.Write(filepath.Join(d.dir(mismatch), "task.json"), record{Task: task}, 4<<20))
	require.NoError(t, os.WriteFile(filepath.Join(d.dir(bad.ID), "task.json"), []byte("{"), 0600))
	d.Close()
	c := d.cfg
	p := c.Projects[r.Project]
	p.MaxActive, p.Memory = 2, "updated notes"
	c.Projects[r.Project] = p
	next, err := New(t.Context(), c)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{bad.ID, mismatch}, next.unavailable)
	_, err = next.get(bad.ID)
	require.Error(t, err)
	_, err = next.create(t.Context(), broken)
	require.ErrorContains(t, err, "ambiguous")
	again, err := next.create(t.Context(), r)
	require.NoError(t, err)
	require.Equal(t, task.ID, again.(Status).ID)
	require.Equal(t, "review", again.(Status).State)
	next.Close()
	p.Checks = map[string]config.CheckConfig{"unit": {Command: "false"}}
	c.Projects[r.Project] = p
	changed, err := New(t.Context(), c)
	require.NoError(t, err)
	previous, err := changed.get(task.ID)
	require.NoError(t, err)
	require.Equal(t, "archived", previous.State)
	_, err = changed.recheck(t.Context(), revisionArg{task.ID, task.Revision})
	require.Error(t, err)
	require.Error(t, Approve(t.Context(), c, task.ID, "commit", task.Revision))
	changed.Close()
	p.Root = t.TempDir()
	c.Projects[r.Project] = p
	moved, err := New(t.Context(), c)
	require.NoError(t, err)
	defer moved.Close()
	_, err = moved.get(task.ID)
	require.Error(t, err)
}

func TestCatalogPagesAndLazyRead(t *testing.T) {
	d, r := fixture(t)
	var task Task
	for i := range 52 {
		r.RequestID = fmt.Sprint(i)
		task = storedTask(r)
		require.NoError(t, d.save(task))
	}
	first, err := d.list(t.Context(), projectArg{Project: r.Project})
	require.NoError(t, err)
	require.Equal(t, 50, first.(map[string]any)["next_offset"])
	require.Equal(t, task.ID, first.(map[string]any)["tasks"].([]Status)[0].ID)
	second, err := d.list(t.Context(), projectArg{Project: r.Project, Offset: 50})
	require.NoError(t, err)
	require.Len(t, second.(map[string]any)["tasks"], 2)
	require.NoError(t, os.WriteFile(filepath.Join(d.dir(task.ID), "task.json"), []byte("{"), 0600))
	_, err = d.status(context.Background(), taskArg{task.ID})
	require.NoError(t, err)
	_, err = d.get(task.ID)
	require.Error(t, err)
}

func TestPinnedSnapshotAndDrift(t *testing.T) {
	d, r := fixture(t)
	p := d.cfg.Projects[r.Project]
	p.IncludeLocal, p.Publish = true, false
	d.cfg.Projects[r.Project] = p
	file := filepath.Join(p.Root, "code.txt")
	require.NoError(t, os.WriteFile(file, []byte("before"), 0600))
	first, err := d.inspect(t.Context(), pageArg{Project: r.Project})
	require.NoError(t, err)
	r.Base = first.(map[string]any)["base"].(string)
	require.NoError(t, os.WriteFile(file, []byte("after"), 0600))
	read, err := d.read(t.Context(), fileArg{Project: r.Project, Base: r.Base, Path: "code.txt"})
	require.NoError(t, err)
	require.Equal(t, "before", read.(map[string]any)["text"])
	_, err = d.inspect(t.Context(), pageArg{Project: r.Project, Base: runGit(t, p.Root, "rev-parse", "HEAD")})
	require.Error(t, err)
	_, err = d.create(t.Context(), r)
	require.ErrorContains(t, err, "changed")
}

func TestSlowNoticeDoesNotOccupyWorker(t *testing.T) {
	d, r := fixture(t)
	d.slots = make(chan struct{}, 1)
	blocked := make(chan struct{})
	started := make(chan struct{}, 1)
	defer close(blocked)
	d.startNotices(func(Status) { started <- struct{}{}; <-blocked })
	// Make checkout fail quickly, before spawning a real executor.
	r.Base = "bad"
	for i := range 2 {
		r.RequestID = fmt.Sprint(i)
		d.mu.Lock()
		result, err := d.enqueue(Task{Status: Status{ID: uuid.NewString(), Round: 1, Project: r.Project}, Request: r}, false)
		d.mu.Unlock()
		require.NoError(t, err)
		require.Equal(t, "failed", waitTask(t, d, result.(Status).ID).State)
		if i == 0 {
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("no notification")
			}
		}
	}
}

func TestPluginSocketByteLimit(t *testing.T) {
	home := "/home/user"
	path := "/" + strings.Repeat("a", 107-len("//plugin.sock"))
	addr, err := PluginSocket(path, home)
	require.NoError(t, err)
	require.Len(t, addr, 107)
	for _, suffix := range []string{"b", "é"} {
		short, err := PluginSocket(path+suffix, home)
		require.NoError(t, err)
		require.Less(t, len(short), 108)
		require.Equal(t, filepath.Join(home, ".opcode", "sockets"), filepath.Dir(short))
		other, err := PluginSocket(path+suffix+"x", home)
		require.NoError(t, err)
		require.NotEqual(t, short, other)
	}
	_, err = PluginSocket(path+"b", path)
	require.Error(t, err)
}

func TestLegacyMigrationRequiresExactPolicyAndFreshReview(t *testing.T) {
	d, r := fixture(t)
	task := storedTask(r)
	task.Evidence = ""
	p := d.cfg.Projects[r.Project]
	p.MaxActive = 1
	d.cfg.Projects[r.Project] = p
	path := filepath.Join(d.dir(task.ID), "task.json")
	require.NoError(t, localstate.Write(path, record{Task: task, Binding: hashProject(p)}, 4<<20))
	d.Close()
	migrated, err := New(t.Context(), d.cfg)
	require.NoError(t, err)
	old, err := migrated.get(task.ID)
	require.NoError(t, err)
	require.Equal(t, "needs_changes", old.State)
	require.Error(t, Approve(t.Context(), d.cfg, old.ID, "commit", old.Revision))
	migrated.Close()
	p.MaxActive = 3
	d.cfg.Projects[r.Project] = p
	reopened, err := New(t.Context(), d.cfg)
	require.NoError(t, err)
	defer reopened.Close()
	again, err := reopened.create(t.Context(), r)
	require.NoError(t, err)
	require.Equal(t, task.ID, again.(Status).ID)
}

func TestConcurrentRequestsAdmitOneTask(t *testing.T) {
	d, r := fixture(t)
	d.slots = make(chan struct{}, 1)
	d.slots <- struct{}{}
	type result struct {
		value any
		err   error
	}
	out := make(chan result, 4)
	for range 4 {
		go func() {
			v, err := d.create(t.Context(), r)
			out <- result{v, err}
		}()
	}
	id := ""
	for range 4 {
		got := <-out
		require.NoError(t, got.err)
		if id == "" {
			id = got.value.(Status).ID
		}
		require.Equal(t, id, got.value.(Status).ID)
	}
	_, err := d.cancelTask(t.Context(), taskArg{id})
	require.NoError(t, err)
	require.Equal(t, "cancelled", waitTask(t, d, id).State)
}
