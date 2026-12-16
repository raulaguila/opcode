package delegation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/raulaguila/opcode/internal/format"
	"github.com/raulaguila/opcode/internal/localstate"
	"github.com/raulaguila/opcode/internal/workflow"
)

type Request struct {
	Project    string   `json:"project"`
	RequestID  string   `json:"request_id"`
	Base       string   `json:"base"`
	Objective  string   `json:"objective"`
	Plan       []string `json:"plan"`
	Acceptance []string `json:"acceptance"`
	Targets    []string `json:"targets,omitempty"`
}

type Status struct {
	Client   string    `json:"client,omitempty"`
	Model    string    `json:"model,omitempty"`
	ID       string    `json:"task_id"`
	Project  string    `json:"project"`
	State    string    `json:"state"`
	Branch   string    `json:"branch"`
	Revision string    `json:"revision,omitempty"`
	Commit   string    `json:"commit,omitempty"`
	Round    int       `json:"round"`
	Updated  time.Time `json:"updated"`
	Error    string    `json:"error,omitempty"`
}
type Check struct {
	Name     string `json:"name"`
	Passed   bool   `json:"passed"`
	Output   string `json:"output"`
	Duration int64  `json:"duration_ms"`
}
type Task struct {
	Status
	Request    Request        `json:"request"`
	Report     *format.Result `json:"agent,omitempty"`
	Checks     []Check        `json:"checks,omitempty"`
	Files      []string       `json:"files,omitempty"`
	Peer       *peerReview    `json:"peer_review,omitempty"`
	ChecksOnly bool           `json:"checks_only,omitempty"`
	Feedback   string         `json:"feedback,omitempty"`
}
type record struct {
	Task
	Binding string `json:"binding"`
}

type Service struct {
	cfg       Config
	agent     map[string]json.RawMessage
	ctx       context.Context
	stop      context.CancelFunc
	release   func()
	mu        sync.Mutex
	wg        sync.WaitGroup
	events    []Status
	preferred string
	tasks     map[string]Task
	jobs      map[string]context.CancelFunc
	slots     chan struct{}
	runAgent  func(context.Context, Task) (*format.Result, error)
}

func New(ctx context.Context, c Config) (*Service, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	admin, hook := os.Getenv("OPCODE_ADMIN_TOKEN"), os.Getenv("OPCODE_WEBHOOK_SECRET")
	if c.AdminListen != "" && (len(admin) < 32 || admin == os.Getenv("OPCODE_MCP_TOKEN") || admin == os.Getenv("OPCODE_MCP_CLIENT_SECRET") || admin == hook) || c.Webhook != "" && len(hook) < 32 {
		return nil, fmt.Errorf("enabled panel or webhook requires its own secret of at least 32 bytes")
	}
	agent, err := c.agentSettings()
	if err != nil {
		return nil, err
	}
	release, err := prepareState(c.State)
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(ctx)
	d := &Service{cfg: c, agent: agent, ctx: ctx, stop: stop, release: release, tasks: map[string]Task{}, jobs: map[string]context.CancelFunc{}, slots: make(chan struct{}, c.Parallel)}
	d.runAgent = d.execute
	if err := d.restore(); err != nil {
		d.Close()
		return nil, err
	}
	if err := d.startPanel(); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

func (d *Service) Close() {
	d.mu.Lock()
	d.stop()
	d.mu.Unlock()
	d.wg.Wait()
	d.release()
}

func (d *Service) dir(id string) string  { return filepath.Join(d.cfg.State, id) }
func (d *Service) tree(id string) string { return filepath.Join(d.dir(id), "work") }
func binding(p Project) string {
	data, _ := json.Marshal(p)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// Stored results belong to the original project and check definitions only.
func (d *Service) restore() error {
	entries, err := os.ReadDir(d.cfg.State)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		id := entry.Name()
		if !entry.IsDir() || !validID(id) {
			continue
		}
		var r record
		err := localstate.Read(filepath.Join(d.dir(id), "task.json"), 4<<20, &r)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || r.ID != id {
			return fmt.Errorf("cannot restore task %s", id)
		}
		p, ok := d.cfg.Projects[r.Project]
		if !ok || r.Binding != binding(p) {
			continue
		}
		if r.State == "queued" || r.State == "running" {
			r.State = "interrupted"
			r.Error = "server stopped during execution; inspect before retrying"
			if err := d.save(r.Task); err != nil {
				return err
			}
		} else {
			d.tasks[id] = r.Task
		}
	}
	return nil
}
func validID(id string) bool { u, err := uuid.Parse(id); return err == nil && u.String() == id }

func (d *Service) save(t Task) error {
	t.Updated = time.Now().UTC()
	r := record{t, binding(d.cfg.Projects[t.Project])}
	if err := localstate.Write(filepath.Join(d.dir(t.ID), "task.json"), r, 4<<20); err != nil {
		return fmt.Errorf("cannot persist task")
	}
	d.tasks[t.ID] = t
	d.events = append(d.events, t.Status)
	if len(d.events) > 80 {
		d.events = d.events[1:]
	}
	log.Printf("task=%s project=%s round=%d state=%s", t.ID, t.Project, t.Round, t.State)
	return nil
}

func (d *Service) projects(context.Context, struct{}) (any, error) {
	var projects []map[string]any
	for _, id := range slices.Sorted(maps.Keys(d.cfg.Projects)) {
		p := d.cfg.Projects[id]
		projects = append(projects, map[string]any{"project": id, "checks": slices.Sorted(maps.Keys(p.Checks)), "publish": p.Publish, "include_local": p.IncludeLocal})
	}
	return map[string]any{"projects": projects}, nil
}
func (d *Service) list(_ context.Context, a projectArg) (any, error) {
	if _, ok := d.cfg.Projects[a.Project]; !ok {
		return nil, fmt.Errorf("unknown project")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	items := []Status{}
	for _, t := range d.tasks {
		if t.Project == a.Project {
			items = append(items, t.Status)
		}
	}
	slices.SortFunc(items, func(a, b Status) int { return b.Updated.Compare(a.Updated) })
	return map[string]any{"tasks": items[:min(50, len(items))]}, nil
}
func (d *Service) get(id string) (Task, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t, ok := d.tasks[id]
	if !ok {
		return Task{}, fmt.Errorf("unknown task")
	}
	return t, nil
}
func (d *Service) status(_ context.Context, a taskArg) (any, error) {
	t, err := d.get(a.ID)
	return t.Status, err
}
func (d *Service) result(_ context.Context, a taskArg) (any, error) { return d.get(a.ID) }

func (r Request) validate(p Project) error {
	if !namePattern.MatchString(r.RequestID) || !oidPattern.MatchString(r.Base) {
		return fmt.Errorf("use a short request_id and the full base SHA from inspect_project")
	}
	if !validText(r.Objective, 2000) || len(r.Plan) == 0 || len(r.Plan) > 24 || len(r.Acceptance) == 0 {
		return fmt.Errorf("objective, 1–24 plan steps and acceptance criteria required")
	}
	for _, line := range r.Plan {
		if !validText(line, 500) {
			return fmt.Errorf("invalid plan step")
		}
	}
	for _, path := range r.Targets {
		if !allowed(path) {
			return fmt.Errorf("invalid or private target")
		}
	}
	return (workflow.Contract{Kind: "change", Acceptance: r.Acceptance, Targets: r.Targets, Checks: slices.Sorted(maps.Keys(p.Checks))}).Validate()
}
func validText(s string, n int) bool {
	return len(s) <= n && strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0)
}

func (d *Service) create(ctx context.Context, r Request) (any, error) {
	p, ok := d.cfg.Projects[r.Project]
	if !ok {
		return nil, fmt.Errorf("unknown project")
	}
	if err := r.validate(p); err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, t := range d.tasks {
		if t.Project == r.Project && t.Request.RequestID == r.RequestID {
			if !sameRequest(t.Request, r) {
				return nil, fmt.Errorf("request_id already used for a different contract")
			}
			return t.Status, nil
		}
	}
	base, err := projectBase(ctx, p)
	if err != nil || base != r.Base {
		return nil, fmt.Errorf("project HEAD unavailable or changed; inspect again")
	}
	id := uuid.NewString()
	return d.enqueue(Task{Status: Status{ID: id, Client: clientName(ctx), Model: d.route(r), Project: r.Project, Branch: "opcode/" + id, Round: 1}, Request: r}, false)
}
func sameRequest(a, b Request) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func (d *Service) enqueue(t Task, checksOnly bool) (any, error) {
	if d.ctx.Err() != nil || len(d.jobs) >= 32 {
		return nil, fmt.Errorf("service stopping or queue full")
	}
	if d.jobs[t.ID] != nil {
		return nil, fmt.Errorf("task is busy")
	}
	if err := d.checkLimits(t); err != nil {
		return nil, err
	}
	t.ChecksOnly = checksOnly
	t.Peer = nil
	t.State = "queued"
	t.Error = ""
	t.Checks = nil
	if err := d.save(t); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(d.ctx)
	d.jobs[t.ID] = cancel
	d.wg.Go(func() { defer cancel(); d.worker(ctx, t, checksOnly) })
	return d.tasks[t.ID].Status, nil
}

func (d *Service) worker(ctx context.Context, t Task, checksOnly bool) {
	select {
	case d.slots <- struct{}{}:
		defer func() { <-d.slots }()
	case <-ctx.Done():
		d.finish(ctx, t, ctx.Err())
		return
	}
	ctx, stop := context.WithTimeout(ctx, time.Duration(d.cfg.Timeout)*time.Second)
	defer stop()
	d.mu.Lock()
	t.State = "running"
	err := d.save(t)
	d.mu.Unlock()
	if err == nil {
		err = d.perform(ctx, &t, checksOnly)
	}
	d.finish(ctx, t, err)
}
func (d *Service) finish(ctx context.Context, t Task, err error) {
	d.mu.Lock()
	delete(d.jobs, t.ID)
	switch {
	case d.ctx.Err() != nil && ctx.Err() != nil:
		t.State = "interrupted"
		t.Error = "service stopped during execution"
	case ctx.Err() != nil:
		t.State = "cancelled"
		t.Error = ctx.Err().Error()
	case err != nil:
		t.State = "failed"
		t.Error = err.Error()
	}
	if d.save(t) != nil {
		t.State = "failed"
		t.Error = "cannot persist task"
		d.tasks[t.ID] = t
		log.Printf("task=%s persistence failure", t.ID)
	}
	status := d.tasks[t.ID].Status
	d.mu.Unlock()
	d.notify(status)
}
func (d *Service) cancelTask(_ context.Context, a taskArg) (any, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if state := d.tasks[a.ID].State; d.jobs[a.ID] == nil || (state != "queued" && state != "running") {
		return nil, fmt.Errorf("task is not running or queued")
	}
	d.jobs[a.ID]()
	return map[string]bool{"cancellation_requested": true}, nil
}
func (d *Service) recheck(_ context.Context, a revisionArg) (any, error) {
	return d.continueTask(a.ID, a.Revision, "", true)
}
func (d *Service) revise(_ context.Context, a changesArg) (any, error) {
	if !validText(a.Feedback, 8000) {
		return nil, fmt.Errorf("review feedback required (max 8000 bytes)")
	}
	return d.continueTask(a.ID, a.Revision, a.Feedback, false)
}
func (d *Service) continueTask(id, revision, feedback string, checksOnly bool) (any, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t, ok := d.tasks[id]
	if !ok || t.Revision == "" || t.Revision != revision || t.Commit != "" || t.State == "interrupted" {
		return nil, fmt.Errorf("unknown, stale or closed revision")
	}
	if !checksOnly {
		t.Feedback = feedback
		t.Round++
	}
	return d.enqueue(t, checksOnly)
}
