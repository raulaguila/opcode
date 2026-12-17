package delegation

import (
	"context"
	"encoding/json"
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
	"github.com/raulaguila/opcode/internal/workflow"
)

type Request struct {
	Version         int                 `json:"contract_version,omitempty"`
	CriterionChecks map[string][]string `json:"criterion_checks,omitempty"`
	Project         string              `json:"project"`
	RequestID       string              `json:"request_id"`
	Base            string              `json:"base"`
	Objective       string              `json:"objective"`
	Plan            []string            `json:"plan"`
	Acceptance      []string            `json:"acceptance"`
	Targets         []string            `json:"targets,omitempty"`
}

type Status struct {
	Step     string    `json:"step,omitempty"`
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
	Independent bool   `json:"independent,omitempty"`
	ExitCode    int    `json:"exit_code,omitempty"`
	Name        string `json:"name"`
	Passed      bool   `json:"passed"`
	Output      string `json:"output"`
	Duration    int64  `json:"duration_ms"`
}
type Task struct {
	AutoRepair  bool   `json:"auto_repair,omitempty"`
	IgnoreStamp string `json:"ignore_stamp,omitempty"`
	Status
	Request    Request        `json:"request"`
	Session    string         `json:"session_id,omitempty"`
	Evidence   string         `json:"evidence,omitempty"`
	Report     *format.Result `json:"agent,omitempty"`
	Checks     []Check        `json:"checks,omitempty"`
	Files      []string       `json:"files,omitempty"`
	Peer       *peerReview    `json:"peer_review,omitempty"`
	ChecksOnly bool           `json:"checks_only,omitempty"`
	Feedback   string         `json:"feedback,omitempty"`
}
type record struct {
	Task
	Binding  string `json:"binding"`
	Identity string `json:"identity,omitempty"`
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
	snapshots snapshotCache
	notices   chan Status
	catalog

	jobs     map[string]context.CancelFunc
	slots    chan struct{}
	runAgent func(context.Context, Task) (*format.Result, error)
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
	d := &Service{cfg: c, agent: agent, ctx: ctx, stop: stop, release: release, catalog: newCatalog(), jobs: map[string]context.CancelFunc{}, slots: make(chan struct{}, c.Parallel)}
	d.runAgent = d.execute
	if err := d.restore(); err != nil {
		d.Close()
		return nil, err
	}
	if c.Webhook != "" {
		d.startNotices(d.notify)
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
func (d *Service) projects(context.Context, struct{}) (any, error) {
	var projects []map[string]any
	for _, id := range slices.Sorted(maps.Keys(d.cfg.Projects)) {
		p := d.cfg.Projects[id]
		projects = append(projects, map[string]any{"project": id, "checks": slices.Sorted(maps.Keys(p.Checks)), "validation_checks": slices.Sorted(maps.Keys(p.ValidationChecks)), "auto_repair_rounds": p.AutoRepairRounds, "publish": p.Publish, "include_local": p.IncludeLocal})
	}
	return map[string]any{"projects": projects, "unavailable_tasks": slices.Clone(d.unavailable)}, nil
}

func (r Request) validate(p Project) error {
	data, _ := json.Marshal(r)
	if containsSecret(string(data)) {
		return fmt.Errorf("remove credentials from the request")
	}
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
	rules, err := readExclusions(p.Root)
	if err != nil {
		return err
	}
	for _, path := range r.Targets {
		if !rules.visible(path) || p.protected(path) {
			return fmt.Errorf("invalid or private target")
		}
	}
	if err := r.validateCriteria(p); err != nil {
		return err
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
	prior, found, err := d.existing(r)
	d.mu.Unlock()
	if found || err != nil {
		return prior, err
	}
	rules, err := readExclusions(p.Root)
	if err != nil {
		return nil, err
	}
	base, err := projectBase(ctx, p)
	if err != nil || base != r.Base {
		return nil, fmt.Errorf("project HEAD unavailable or changed; inspect again")
	}
	// Git can block. Recheck the key under the admission lock after the read.
	d.mu.Lock()
	defer d.mu.Unlock()
	if prior, found, err := d.existing(r); found || err != nil {
		return prior, err
	}
	id := uuid.NewString()
	return d.enqueue(Task{Status: Status{ID: id, Client: clientName(ctx), Model: d.route(r), Project: r.Project, Branch: "opcode/" + id, Round: 1}, Request: r, IgnoreStamp: rules.stamp}, false)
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
	t.prepare(checksOnly)
	if err := d.save(t); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(d.ctx)
	d.jobs[t.ID] = cancel
	d.wg.Go(func() { defer cancel(); d.worker(ctx, t) })
	return d.tasks[t.ID], nil
}

func (d *Service) worker(ctx context.Context, t Task) {
	select {
	case d.slots <- struct{}{}:
		defer func() { <-d.slots }()
	case <-ctx.Done():
		d.finish(ctx, t, ctx.Err())
		return
	}
	d.runRounds(ctx, t)
}
func (t *Task) prepare(checksOnly bool) {
	if !checksOnly {
		if t.Report != nil && t.Report.SessionID != "" {
			t.Session = t.Report.SessionID
		}
		t.Report = nil
		t.Evidence = ""
	}
	t.ChecksOnly = checksOnly
	t.Peer = nil
	t.Step = "checkout"
	t.State = "queued"
	t.Error = ""
	t.Checks = nil
}
func (d *Service) finish(ctx context.Context, t Task, err error) {
	d.mu.Lock()
	delete(d.jobs, t.ID)
	if ctx.Err() != nil {
		if d.ctx.Err() != nil && (t.ChecksOnly || t.canResumeChecks()) {
			t.Checks, t.Peer = nil, nil
		} else if !t.ChecksOnly {
			t.Evidence = ""
		}
	}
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
		d.index(t.Status, t.Request.RequestID)
		log.Printf("task=%s persistence failure", t.ID)
	}
	status := d.tasks[t.ID]
	d.mu.Unlock()
	if d.notices != nil {
		select {
		case d.notices <- status:
		default:
			log.Printf("task=%s webhook queue full, dropping notice", status.ID)
		}
	}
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
	if !validText(a.Feedback, 8000) || containsSecret(a.Feedback) {
		return nil, fmt.Errorf("review feedback required (max 8000 bytes)")
	}
	return d.continueTask(a.ID, a.Revision, a.Feedback, false)
}
func (d *Service) continueTask(id, revision, feedback string, checksOnly bool) (any, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t, err := d.load(id)
	if err != nil || t.State == "archived" || t.Revision == "" || t.Revision != revision || t.Commit != "" || t.State == "interrupted" {
		return nil, fmt.Errorf("unknown, stale or closed revision")
	}
	if checksOnly && !t.completed() {
		return nil, fmt.Errorf("current round requires a completed implementation before rechecking")
	}
	if !checksOnly {
		if d.jobs[id] != nil {
			return nil, fmt.Errorf("task is busy")
		}
		if d.stalled(t, feedback) {
			return nil, fmt.Errorf("repeated failure or unchanged revision; reassess the plan")
		}
		if err := d.archiveAttempt(t); err != nil {
			return nil, err
		}
		t.AutoRepair = false
		t.Feedback = feedback
		t.Round++
	}
	return d.enqueue(t, checksOnly)
}
