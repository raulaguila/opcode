package delegation

import (
	"bytes"
	"context"

	"encoding/json"
	"fmt"
	"io"

	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/server"
	"github.com/raulaguila/opcode/internal/llm/tools"
)

type clientKey struct{}

func clientName(ctx context.Context) string {
	name, _ := ctx.Value(clientKey{}).(string)
	if s, ok := server.ClientSessionFromContext(ctx).(server.SessionWithClientInfo); ok && name == "" {
		name = s.GetClientInfo().Name
	}
	if namePattern.MatchString(name) {
		return name
	}
	return "unknown"
}

func (c Config) validateEndpoints() error {
	if c.AdminListen != "" {
		addr, err := netip.ParseAddrPort(c.AdminListen)
		if err != nil || addr.Addr().String() != "127.0.0.1" || addr.Port() == 0 || addr.String() != c.AdminListen {
			return fmt.Errorf("set adminListen to 127.0.0.1:PORT and OPCODE_ADMIN_TOKEN to a private token of at least 32 bytes")
		}
	}
	if c.Webhook != "" {
		u, err := url.Parse(c.Webhook)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return fmt.Errorf("set an HTTPS webhook and OPCODE_WEBHOOK_SECRET of at least 32 bytes")
		}
	}
	return nil
}

func (c Config) agentSettings() (map[string]json.RawMessage, error) {
	a, err := loadAgent(c.Agent)
	if err != nil {
		return nil, err
	}
	for _, p := range c.Projects {
		if p.ComplexModel != "" {
			if _, err := selectModel(a, p.ComplexModel); err != nil {
				return nil, err
			}
		}
	}
	return a, nil
}

func selectModel(agent map[string]json.RawMessage, name string) (any, error) {
	var profiles map[string]json.RawMessage
	var agents map[string]map[string]any
	if json.Unmarshal(agent["models"], &profiles) != nil || profiles[name] == nil || json.Unmarshal(agent["agents"], &agents) != nil || agents["coder"] == nil {
		return nil, fmt.Errorf("unknown model profile %q", name)
	}
	agents["coder"]["model"] = name
	return agents, nil
}

func (d *Service) route(r Request) string {
	if d.preferred != "" {
		return d.preferred
	}
	if len(r.Plan) >= 5 || len(r.Targets) >= 4 {
		return d.cfg.Projects[r.Project].ComplexModel
	}
	return ""
}

// Called under the queue lock. Rechecking a revision does not spend a coding round.
func (d *Service) checkLimits(t Task) error {
	p := d.cfg.Projects[t.Project]
	rounds := p.MaxRounds
	if rounds == 0 {
		rounds = 5
	}
	if t.Round > rounds {
		return fmt.Errorf("project coding round limit reached")
	}
	if p.MaxActive > 0 {
		active := 0
		for id := range d.jobs {
			if d.tasks[id].Project == t.Project {
				active++
			}
		}
		if active >= p.MaxActive {
			return fmt.Errorf("project job limit reached")
		}
	}
	return nil
}

func (t Task) canResumeChecks() bool {
	return t.completed() && (t.Step == "validate" || t.Step == "review" || strings.HasPrefix(t.Step, "checked:"))
}

// Only the operator can resume, after inspecting the actual interrupted tree.
func (d *Service) resume(ctx context.Context, a revisionArg) (any, error) {
	t, loadErr := d.get(a.ID)
	if loadErr != nil || t.State != "interrupted" || t.Commit != "" {
		return nil, fmt.Errorf("requires interrupted task")
	}
	tOriginal := t.Status
	if t.canResumeChecks() {
		t.ChecksOnly = true
	}
	if _, err := os.Lstat(d.tree(t.ID)); err == nil {
		rev, files, err := d.snapshot(ctx, t)
		if err != nil || rev != a.Revision || t.ChecksOnly && rev != t.Revision {
			return nil, fmt.Errorf("inspect the interrupted worktree again")
		}
		t.Revision, t.Files = rev, files
	} else if !os.IsNotExist(err) || a.Revision != "" || t.Revision != "" || t.Round != 1 {
		return nil, fmt.Errorf("missing worktree")
	}
	if !t.ChecksOnly && t.Revision != "" {
		if err := d.archiveAttempt(t); err != nil {
			return nil, err
		}
		t.Round++
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tasks[a.ID] != tOriginal {
		return nil, fmt.Errorf("task changed during inspection")
	}
	return d.enqueue(t, t.ChecksOnly)
}

var modelName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,149}$`)

type peerReview struct {
	Accepted bool   `json:"accepted"`
	Reason   string `json:"reason"`
}

func (d *Service) review(ctx context.Context, t *Task, name string) error {
	page, err := d.diffPage(ctx, *t, 0)
	if err != nil {
		return err
	}
	if page["next_offset"] != nil {
		return fmt.Errorf("diff exceeds independent review limit")
	}
	diff, ok := page["text"].(string)
	if !ok {
		return fmt.Errorf("missing review diff")
	}
	body := reviewBody(*t, name, diff)
	var result struct {
		Message struct{ Content string }
		Done    bool
	}
	if err := ollamaRequest(ctx, "/api/chat", body, &result); err != nil || !result.Done {
		return fmt.Errorf("independent reviewer unavailable")
	}
	var verdict peerReview
	if json.Unmarshal([]byte(result.Message.Content), &verdict) != nil || !validText(verdict.Reason, 4000) {
		return fmt.Errorf("invalid reviewer response")
	}
	verdict.Reason = tools.RedactCredentials(verdict.Reason)
	t.Peer = &verdict
	return nil
}

func ollamaRequest(ctx context.Context, path string, body []byte, out any) error {
	if body == nil {
		return retryMetadata(ctx, func() error { return ollamaOnce(ctx, path, nil, out) })
	}
	return ollamaOnce(ctx, path, body, out)
}
func ollamaOnce(ctx context.Context, path string, body []byte, out any) error {
	method := "GET"
	if body != nil {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://127.0.0.1:11434"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 120 * time.Second, CheckRedirect: noRedirect}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20+1))
	if err != nil || res.StatusCode != 200 || len(data) > 1<<20 {
		return fmt.Errorf("invalid local Ollama response")
	}
	return json.Unmarshal(data, out)
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// ProbeLocalModel queries only the loopback Ollama metadata endpoint.
func (c Config) ProbeLocalModel(ctx context.Context) (string, error) {
	a, err := c.agentSettings()
	if err != nil {
		return "", fmt.Errorf("invalid agent configuration")
	}
	var agents map[string]struct{ Model string }
	var models map[string]struct {
		API  string
		Name string `json:"api_model"`
	}
	var result struct{ Capabilities []string }
	_ = json.Unmarshal(a["agents"], &agents)
	_ = json.Unmarshal(a["models"], &models)
	m := models[agents["coder"].Model]
	if m.API != "ollama" {
		return "", nil
	}
	body, _ := json.Marshal(map[string]string{"model": m.Name})
	if err := retryMetadata(ctx, func() error { return ollamaOnce(ctx, "/api/show", body, &result) }); err != nil {
		return "", fmt.Errorf("local Ollama unreachable or model missing")
	}
	for _, cap := range result.Capabilities {
		if cap == "tools" {
			return m.Name, nil
		}
	}
	return "", fmt.Errorf("model does not advertise tools")
}
