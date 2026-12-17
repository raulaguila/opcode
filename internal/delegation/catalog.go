package delegation

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/raulaguila/opcode/internal/localstate"
)

// The service mutex protects the catalog. Only status and lookup keys live
// here. Large agent reports and command output stay in the task directory.
type requestKey struct {
	Project   string `json:"project"`
	RequestID string `json:"request_id"`
}
type positions struct{ all, project *list.Element }
type catalog struct {
	tasks       map[string]Status
	requests    map[requestKey]string
	order       map[string]*list.List
	positions   map[string]positions
	unavailable []string
}

func newCatalog() catalog {
	return catalog{tasks: make(map[string]Status), requests: make(map[requestKey]string), order: make(map[string]*list.List), positions: make(map[string]positions)}
}
func (c *catalog) index(s Status, request string) {
	c.tasks[s.ID] = s
	key := requestKey{s.Project, request}
	if prev, ok := c.requests[key]; ok && prev != s.ID {
		c.requests[key] = ""
	} else {
		c.requests[key] = s.ID
	}
	if where, ok := c.positions[s.ID]; ok {
		c.order[""].MoveToFront(where.all)
		c.order[s.Project].MoveToFront(where.project)
		return
	}
	insert := func(project string) *list.Element {
		if c.order[project] == nil {
			c.order[project] = list.New()
		}
		return c.order[project].PushFront(s.ID)
	}
	c.positions[s.ID] = positions{insert(""), insert(s.Project)}
}
func (c *catalog) page(project string, offset, limit int) []Status {
	rows := []Status{}
	if l := c.order[project]; l != nil {
		for e := l.Front(); e != nil && len(rows) < limit; e = e.Next() {
			if offset > 0 {
				offset--
				continue
			}
			rows = append(rows, c.tasks[e.Value.(string)])
		}
	}
	return rows
}
func (d *Service) list(_ context.Context, a projectArg) (any, error) {
	if _, ok := d.cfg.Projects[a.Project]; !ok || a.Offset < 0 {
		return nil, fmt.Errorf("unknown project or invalid offset")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	rows := d.page(a.Project, a.Offset, 51)
	out := map[string]any{"tasks": rows[:min(50, len(rows))]}
	if len(rows) > 50 {
		out["next_offset"] = a.Offset + 50
	}
	return out, nil
}
func (d *Service) status(_ context.Context, a taskArg) (any, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	s, ok := d.tasks[a.ID]
	if !ok {
		return nil, fmt.Errorf("unknown task")
	}
	return s, nil
}

func validID(id string) bool { u, err := uuid.Parse(id); return err == nil && u.String() == id }
func hashProject(p Project) string {
	data, _ := json.Marshal(p)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func identity(p Project) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(p.Root)))
}

// Only the root, local snapshot policy, checks, reviewer and publication
// permissions affect whether prior evidence is still usable.
func binding(p Project) string {
	p.AutoRepairRounds = 0
	p.MaxActive, p.MaxRounds, p.Memory, p.ComplexModel = 0, 0, "", ""
	return hashProject(p)
}
func (r record) validMetadata(id string) bool {
	if r.ID != id || r.Request.Project != r.Project || !namePattern.MatchString(r.Request.RequestID) || r.Round < 1 || r.Round > 32 {
		return false
	}
	switch r.State {
	case "queued", "running", "interrupted", "cancelled", "failed", "review", "needs_changes", "committed", "pushed":
		return true
	}
	return false
}
func (r record) matches(p Project) bool {
	if r.Identity == "" {
		return r.Binding == hashProject(p)
	}
	return r.Identity == identity(p) && r.Binding == binding(p)
}

func (d *Service) restore() error {
	entries, err := os.ReadDir(d.cfg.State)
	if err != nil {
		return err
	}
	type row struct {
		Status
		key string
	}
	rows := make([]row, 0, len(entries))
	for _, entry := range entries {
		id := entry.Name()
		if !entry.IsDir() || !validID(id) {
			continue
		}
		s, key, err := d.restoreOne(id)
		if err != nil {
			d.unavailable = append(d.unavailable, id)
			log.Printf("task=%s unavailable during restore: %v", id, err)
			d.blockKey(id)
			continue
		}
		if s.ID != "" {
			rows = append(rows, row{s, key})
		}
	}
	slices.SortFunc(rows, func(a, b row) int {
		if n := a.Updated.Compare(b.Updated); n != 0 {
			return n
		}
		return strings.Compare(a.ID, b.ID)
	})
	for _, r := range rows {
		d.index(r.Status, r.key)
	}
	return nil
}

// Keep an independent idempotency key so damage to a report cannot authorize
// a second execution. Never trust an unreadable record for publication.
func (d *Service) blockKey(id string) {
	var k requestKey
	if localstate.Read(filepath.Join(d.dir(id), "request.json"), 1024, &k) == nil {
		d.requests[k] = ""
	}
}
func (d *Service) restoreOne(id string) (Status, string, error) {
	var r record
	err := localstate.Read(filepath.Join(d.dir(id), "task.json"), 4<<20, &r)
	if err != nil {
		return Status{}, "", err
	}
	if !r.validMetadata(id) {
		return Status{}, "", errors.New("invalid task metadata")
	}
	p, ok := d.cfg.Projects[r.Project]
	if !ok || r.Identity != "" && r.Identity != identity(p) {
		return Status{}, "", nil
	}
	if r.Identity == "" {
		if !r.matches(p) {
			d.requests[requestKey{r.Project, r.Request.RequestID}] = ""
			return Status{}, "", errors.New("legacy project configuration mismatch")
		}
		// Migrate only when the complete old configuration matches.
		if err := d.persist(r.Task, true); err != nil {
			return Status{}, "", err
		}
	}
	if !r.matches(p) {
		r.State = "archived"
		r.Error = "project validation policy changed; read only"
	} else if r.State == "queued" || r.State == "running" {
		r.State = "interrupted"
		r.Error = "server stopped during execution; inspect before retrying"
		r.Updated = time.Now().UTC()
		if err := d.persist(r.Task, false); err != nil {
			return Status{}, "", err
		}
	} else if r.State == "review" {
		if err := d.reconcileCommit(&r.Task, p); err != nil {
			return Status{}, "", err
		}
	}
	if r.State == "review" && !r.verified(p, r.Revision) {
		r.State = "needs_changes"
		r.Error = "missing current implementation evidence; request a new coding round"
	}
	return r.Status, r.Request.RequestID, nil
}

// Retain completed attempts for local inspection, never for authorization.
func (d *Service) archiveAttempt(t Task) error {
	name := fmt.Sprintf("round-%02d.json", t.Round)
	if err := localstate.Write(filepath.Join(d.dir(t.ID), "history", name), t, 4<<20); err != nil {
		return fmt.Errorf("cannot preserve previous coding round")
	}
	return nil
}

func (d *Service) persist(t Task, initial bool) error {
	p := d.cfg.Projects[t.Project]
	if initial {
		key := requestKey{t.Project, t.Request.RequestID}
		if err := localstate.Write(filepath.Join(d.dir(t.ID), "request.json"), key, 1024); err != nil {
			return err
		}
	}
	return localstate.Write(filepath.Join(d.dir(t.ID), "task.json"), record{Task: t, Binding: binding(p), Identity: identity(p)}, 4<<20)
}
func (d *Service) save(t Task) error {
	t.Updated = time.Now().UTC()
	_, known := d.tasks[t.ID]
	if err := d.persist(t, !known); err != nil {
		return fmt.Errorf("cannot persist task")
	}
	d.index(t.Status, t.Request.RequestID)
	d.events = append(d.events, t.Status)
	if len(d.events) > 80 {
		d.events = d.events[1:]
	}
	log.Printf("task=%s project=%s round=%d state=%s", t.ID, t.Project, t.Round, t.State)
	return nil
}
func (d *Service) get(id string) (Task, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.load(id)
}
func (d *Service) load(id string) (Task, error) {
	s, ok := d.tasks[id]
	if !ok {
		return Task{}, fmt.Errorf("unknown task")
	}
	var r record
	if localstate.Read(filepath.Join(d.dir(id), "task.json"), 4<<20, &r) != nil || !r.validMetadata(id) || r.Project != s.Project || !r.Updated.Equal(s.Updated) || r.Identity != identity(d.cfg.Projects[s.Project]) || s.State != "archived" && !r.matches(d.cfg.Projects[s.Project]) {
		return Task{}, fmt.Errorf("task record unavailable or changed")
	}
	r.Status = s
	return r.Task, nil
}
func (d *Service) existing(r Request) (any, bool, error) {
	id, found := d.requests[requestKey{r.Project, r.RequestID}]
	if !found {
		return nil, false, nil
	}
	if id == "" {
		return nil, true, fmt.Errorf("ambiguous request_id; recover task records first")
	}
	t, err := d.load(id)
	if err != nil {
		return nil, true, err
	}
	if !sameRequest(t.Request, r) {
		return nil, true, fmt.Errorf("request_id already used for a different contract")
	}
	return t.Status, true, nil
}
