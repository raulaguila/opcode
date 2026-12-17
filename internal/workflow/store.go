package workflow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Mode string

const (
	Ask     Mode = "ask"
	Plan    Mode = "plan"
	Execute Mode = "execute"
)

func (m Mode) Valid() bool { return m == Ask || m == Plan || m == Execute }

type Step struct {
	Title  string `json:"title"`
	Status string `json:"status"`
}
type Receipt struct {
	Name     string `json:"name"`
	Command  string `json:"command_hash"`
	Revision int64  `json:"revision"`
	Digest   string `json:"digest"`
	Passed   bool   `json:"passed"`
	At       int64  `json:"at"`
	Duration int64  `json:"duration_ms,omitempty"` // how long the command ran
}
type Task struct {
	Contract          *Contract     `json:"contract,omitempty"`
	SessionID         string        `json:"session_id"`
	Mode              Mode          `json:"mode"`
	Objective         string        `json:"objective,omitempty"`
	Steps             []Step        `json:"steps,omitempty"`
	Criteria          []string      `json:"criteria,omitempty"`
	Checks            []string      `json:"checks,omitempty"`
	Status            string        `json:"status"`
	Revision          int64         `json:"revision"`
	Digest            string        `json:"digest,omitempty"`
	Changed           bool          `json:"changed"`
	Validation        []Receipt     `json:"validation,omitempty"`
	FileChanges       []FileReceipt `json:"file_changes,omitempty"`
	WorkspaceRequired bool          `json:"workspace_required,omitempty"`
	Summary           string        `json:"summary,omitempty"`
	RequiresChanges   bool          `json:"requires_changes,omitempty"`
	StartDigest       string        `json:"start_digest,omitempty"`
	NoChangeReason    string        `json:"no_change_reason,omitempty"`
}

// Store owns task state only. It never stores or restores permission grants.
type Store struct {
	mu      sync.Mutex
	db      *sql.DB
	root    string
	initial Mode
	memory  map[string]Task
}

func New(db *sql.DB, root string, initial Mode) *Store {
	if !initial.Valid() {
		initial = Execute
	}
	root, _ = filepath.Abs(root)
	return &Store{db: db, root: filepath.Clean(root), initial: initial, memory: map[string]Task{}}
}
func clone(t Task) Task {
	if t.Contract != nil {
		c := *t.Contract
		c.Targets = slices.Clone(c.Targets)
		c.Acceptance = slices.Clone(c.Acceptance)
		c.Checks = slices.Clone(c.Checks)
		t.Contract = &c
	}
	t.Steps = slices.Clone(t.Steps)
	t.Criteria = slices.Clone(t.Criteria)
	t.Checks = slices.Clone(t.Checks)
	t.Validation = slices.Clone(t.Validation)
	t.FileChanges = slices.Clone(t.FileChanges)
	return t
}

// ErrConflict signals a concurrent change. The caller must reload the task
// before deciding whether the original operation is still appropriate.
var ErrConflict = errors.New("workflow changed concurrently; reload the task")

func (s *Store) get(ctx context.Context, id string) (Task, string, error) {
	if id == "" {
		return Task{}, "", fmt.Errorf("session is required")
	}
	if s.db == nil {
		if t, ok := s.memory[id]; ok {
			return clone(t), "", nil
		}
		return Task{SessionID: id, Mode: s.initial, Status: "idle"}, "", nil
	}
	var root, raw string
	err := s.db.QueryRowContext(ctx, "SELECT root, state FROM agent_workflows WHERE session_id = ?", id).Scan(&root, &raw)
	if err == nil {
		if root != s.root {
			return Task{}, "", fmt.Errorf("task belongs to another project")
		}
		var t Task
		if len(raw) > 262144 || json.Unmarshal([]byte(raw), &t) != nil || t.SessionID != id || !t.Mode.Valid() {
			return Task{}, "", fmt.Errorf("invalid saved task")
		}
		return t, raw, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Task{}, "", err
	}

	return Task{SessionID: id, Mode: s.initial, Status: "idle"}, "", nil
}
func (s *Store) Get(ctx context.Context, id string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, _, err := s.get(ctx, id)
	return t, err
}
func (s *Store) update(ctx context.Context, id string, change func(*Task) error) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, previous, err := s.get(ctx, id)
	if err != nil {
		return Task{}, err
	}
	if err = change(&t); err != nil {
		return Task{}, err
	}
	raw, err := json.Marshal(t)
	if err != nil {
		return Task{}, err
	}
	if len(raw) > 262144 {
		return Task{}, fmt.Errorf("task exceeds storage limit")
	}
	if s.db != nil {
		var res sql.Result
		if previous == "" {
			res, err = s.db.ExecContext(ctx, "INSERT INTO agent_workflows(session_id,root,state) VALUES(?,?,?) ON CONFLICT(session_id) DO NOTHING", id, s.root, string(raw))
		} else {
			res, err = s.db.ExecContext(ctx, "UPDATE agent_workflows SET state=? WHERE session_id=? AND root=? AND state=?", string(raw), id, s.root, previous)
		}
		if err != nil {
			return Task{}, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return Task{}, err
		}
		if n != 1 {
			return Task{}, ErrConflict
		}
	} else {
		s.memory[id] = clone(t)
	}
	return clone(t), nil
}
func (s *Store) SetMode(ctx context.Context, id string, mode Mode) (Task, error) {
	if !mode.Valid() {
		return Task{}, fmt.Errorf("mode must be ask, plan or execute")
	}
	return s.update(ctx, id, func(t *Task) error { t.Mode = mode; return nil })
}
func (s *Store) Resume(ctx context.Context, id string) (Task, error) {
	return s.update(ctx, id, func(t *Task) error {
		if t.Mode == Execute && t.Objective != "" && t.Status != "completed" {
			t.Status = "in_progress"
		}
		return nil
	})
}
func (s *Store) UpdatePlan(ctx context.Context, id, objective string, steps []Step, criteria, checks []string) (Task, error) {
	if strings.TrimSpace(objective) == "" || len(objective) > 2000 || len(steps) < 1 || len(steps) > 24 || len(criteria) < 1 || len(criteria) > 16 || len(checks) > 16 {
		return Task{}, fmt.Errorf("plan requires objective, 1–24 steps, 1–16 criteria and at most 16 checks")
	}
	if err := validatePlanSteps(steps); err != nil {
		return Task{}, err
	}
	for _, text := range append(slices.Clone(criteria), checks...) {
		if strings.TrimSpace(text) == "" || len(text) > 500 {
			return Task{}, fmt.Errorf("invalid criterion or check")
		}
	}
	return s.update(ctx, id, func(t *Task) error {
		if t.Mode == Ask {
			return fmt.Errorf("planning is unavailable in ask mode")
		}
		t.Objective = objective
		t.Steps = slices.Clone(steps)
		t.Criteria = slices.Clone(criteria)
		t.Checks = slices.Clone(checks)
		t.Status = "in_progress"
		t.Summary = ""
		return nil
	})
}

// StaleValidation is the summary of a finished task whose files changed later:
// its work ended, only its check receipts aged.
const StaleValidation = "Files changed after validation"

func (s *Store) Observe(ctx context.Context, id, digest string) (Task, error) {
	return s.update(ctx, id, func(t *Task) error {
		if digest == "" {
			t.Validation = nil
			t.Digest = ""
			return nil
		}
		if t.Digest != "" && digest != t.Digest {
			t.Revision++
			t.Changed = true
			if t.Status == "completed" {
				t.Status = "blocked"
				t.Summary = StaleValidation
			}
		}
		t.Digest = digest
		return nil
	})
}
func (s *Store) InvalidateChecks(ctx context.Context, id string, names []string) error {
	_, err := s.update(ctx, id, func(t *Task) error {
		t.Validation = slices.DeleteFunc(t.Validation, func(r Receipt) bool { return slices.Contains(names, r.Name) })
		return nil
	})
	return err
}

func (s *Store) Mutated(ctx context.Context, id string) error {
	_, err := s.update(ctx, id, func(t *Task) error {
		invalidateTaskChecks(t)
		t.WorkspaceRequired = true
		return nil
	})
	return err
}
func (s *Store) RecordCheck(ctx context.Context, id string, r Receipt) error {
	_, err := s.update(ctx, id, func(t *Task) error {
		r.Command = fmt.Sprintf("%x", sha256.Sum256([]byte(r.Command)))
		r.Revision = t.Revision
		r.At = time.Now().Unix()
		if r.Digest == "" || r.Digest != t.Digest {
			r.Passed = false
		}
		t.Validation = slices.DeleteFunc(t.Validation, func(old Receipt) bool { return old.Name == r.Name })
		t.Validation = append(t.Validation, r)
		if len(t.Validation) > 32 {
			t.Validation = t.Validation[len(t.Validation)-32:]
		}
		return nil
	})
	return err
}
func (t Task) ValidationProblem(commands map[string]string) string {
	// A check that failed on these very files says the work is not done,
	// whether or not anything changed.
	latest := map[string]bool{}
	var order []string
	for _, r := range t.Validation {
		if r.Digest != "" && r.Digest == t.Digest {
			if _, seen := latest[r.Name]; !seen {
				order = append(order, r.Name)
			}
			latest[r.Name] = r.Passed
		}
	}
	for _, name := range order {
		if !latest[name] {
			return "Check " + name + " failed on the current files; fix what it reports and run it again, or finish with status partial"
		}
	}
	required := t.requiredValidationNames()
	if len(required) == 0 && t.Changed && !(t.HasFileChanges() && !t.WorkspaceRequired && len(commands) == 0) {
		if len(commands) == 0 {
			// The model cannot add checks itself; without this it retries completed until the repair limit.
			return "Changes require checks, but this project configures none and only the user can add them; bash results do not count. Do not retry completed: call finish_task with status partial and say validation is pending until checks are configured"
		}
		return "Changes require checks for the current revision; run run_checks"
	}

	for _, name := range required {

		if !t.hasCurrentValidation(name, commands) {
			return "Missing or outdated validation: " + name
		}
	}
	return ""
}
func (s *Store) Finish(ctx context.Context, id, status, summary string, commands map[string]string) (Task, error) {
	return s.FinishWithReason(ctx, id, status, summary, "", commands)
}

// BeginTurn records the actual baseline before generation. It does not confer permissions.
func (s *Store) BeginTurn(ctx context.Context, id string, requiresChanges bool, resume ...bool) (Task, error) {
	return s.update(ctx, id, func(t *Task) error {
		if len(resume) == 0 || !resume[0] || !t.RequiresChanges || t.Status == "completed" || t.Status == "idle" {
			if len(t.FileChanges) > 0 && !t.WorkspaceRequired && t.Objective == "" {
				t.Changed = false
				t.Status = "idle"
				t.Summary = ""
			}
			t.RequiresChanges = requiresChanges
			t.StartDigest = t.Digest
			t.NoChangeReason = ""
			t.FileChanges = nil
			t.WorkspaceRequired = false
		}
		return nil
	})
}

func (t Task) CompletionProblem() string {
	if t.HasFileChanges() {
		return ""
	}
	if t.Mode == Execute && t.RequiresChanges && (t.StartDigest == "" || t.Digest == "") {
		return "Implementation cannot be verified: the workspace fingerprint is unavailable"
	}
	if t.Mode == Execute && t.RequiresChanges && t.StartDigest == t.Digest && strings.TrimSpace(t.NoChangeReason) == "" {
		return "Implementation requested but no file changes were verified. Implement the requested change or call finish_task with an explicit no_change_reason explaining why no change is needed; mark blocked/partial when unfinished"
	}
	return ""
}

func (s *Store) FinishWithReason(ctx context.Context, id, status, summary, noChangeReason string, commands map[string]string) (Task, error) {
	if len(summary) > 2000 || len(noChangeReason) > 2000 || (status != "planned" && status != "completed" && status != "blocked" && status != "partial") {
		return Task{}, fmt.Errorf("invalid task status or summary")
	}
	return s.update(ctx, id, func(t *Task) error {
		if status == "completed" {
			if err := t.validateCompletion(noChangeReason, commands); err != nil {
				return err
			}
		}
		if status == "planned" && len(t.Steps) == 0 {
			return fmt.Errorf("save the plan before marking it planned")
		}
		t.Status = status
		t.Summary = summary
		return nil
	})
}
func (s *Store) Reset(ctx context.Context, id string) (Task, error) {
	return s.update(ctx, id, func(t *Task) error { *t = Task{SessionID: id, Mode: t.Mode, Status: "idle"}; return nil })
}

func validatePlanSteps(steps []Step) error {
	doing := 0
	for _, step := range steps {
		if strings.TrimSpace(step.Title) == "" || len(step.Title) > 500 || (step.Status != "pending" && step.Status != "in_progress" && step.Status != "completed") {
			return fmt.Errorf("invalid plan step")
		}
		if step.Status == "in_progress" {
			doing++
		}
	}
	if doing > 1 {
		return fmt.Errorf("only one step may be in progress")
	}
	return nil
}

func (t Task) requiredValidationNames() []string {
	required := slices.Clone(t.Checks)
	if t.Contract != nil {
		for _, name := range t.Contract.Checks {
			if !slices.Contains(required, name) {
				required = append(required, name)
			}
		}
	}
	if len(required) == 0 && t.Changed {
		for _, r := range t.Validation {
			if !slices.Contains(required, r.Name) {
				required = append(required, r.Name)
			}
		}
	}

	return required
}

func (t Task) hasCurrentValidation(name string, commands map[string]string) bool {
	valid := false
	for _, r := range t.Validation {
		if r.Name == name && r.Passed && r.Digest != "" && r.Digest == t.Digest && r.Revision == t.Revision && commands[name] != "" && fmt.Sprintf("%x", sha256.Sum256([]byte(commands[name]))) == r.Command {
			valid = true
		}
	}
	return valid
}

func (t *Task) validateCompletion(noChangeReason string, commands map[string]string) error {
	t.NoChangeReason = strings.TrimSpace(noChangeReason)
	if problem := t.CompletionProblem(); problem != "" {
		return errors.New(problem)
	}
	if t.Mode != Execute {
		return fmt.Errorf("completion requires execute mode")
	}
	var open []string
	last := -1
	for i, step := range t.Steps {
		if step.Status != "completed" {
			open, last = append(open, strconv.Quote(step.Title)), i
		}
	}
	// A closing step such as "report the results" ends with this very call.
	closing := len(open) == 1 && t.Steps[last].Status == "in_progress"
	if len(open) > 0 && !closing {
		shown := open[:min(3, len(open))]
		return fmt.Errorf("plan has %d incomplete step(s): %s. If they are done, mark them completed with update_plan and call finish_task again; if not, do them or finish with status partial", len(open), strings.Join(shown, ", "))
	}
	if problem := t.ValidationProblem(commands); problem != "" {
		return errors.New(problem)
	}
	if closing {
		t.Steps = slices.Clone(t.Steps)
		t.Steps[last].Status = "completed"
	}
	return nil
}
