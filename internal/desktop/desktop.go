// Package desktop serves the proposal's interface as a local web app: the
// page runs in an app window, the agent and its services run here. It owns
// no agent, permission or storage logic; it calls the same services the
// terminal interface does.
//
// The page is reachable only from this machine and only by the window that
// was launched with the per-run key: every API call carries the key in a
// header, the Host must be the loopback address that was bound (no DNS
// rebinding), and a request from any other origin is refused.
package desktop

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/raulaguila/opcode/internal/app"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/fileutil"
	"github.com/raulaguila/opcode/internal/llm/agent"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/raulaguila/opcode/internal/workflow"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

//go:embed web
var web embed.FS

const maxBody = 64 << 10

// Server is one app window's backend.
type Server struct {
	app      *app.App
	history  historyCache
	key      string
	ticket   string // single use: the URL shows in process listings, the key must not
	host     string // "127.0.0.1:port", fixed once listening
	mu       sync.Mutex
	feeds    map[chan string]struct{}
	failures map[string]string // a session's last run error, until its next prompt

	filesCache []string // the workspace's file names, for @ mentions
	searchMu   sync.Mutex
	searched   string   // the last query searched past the listing's limit
	found      []string // and its matches
	searchedAt time.Time
	filesAt    time.Time
}

// New creates the backend and its per-run key.
func New(application *app.App) (*Server, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	// The window can answer the agent's questions, so the agent may ask them.
	application.Questions.SetInteractive(true)
	ticket := make([]byte, 32)
	if _, err := rand.Read(ticket); err != nil {
		return nil, err
	}
	return &Server{app: application, key: hex.EncodeToString(raw), ticket: hex.EncodeToString(ticket), feeds: map[chan string]struct{}{}, failures: map[string]string{}}, nil
}

// Listen binds a random loopback port and returns the URL that opens the app.
// The fragment, which browsers never send to a server, carries a one-time
// ticket: a browser's command line is readable by every local user.
func (s *Server) Listen() (net.Listener, string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	s.host = listener.Addr().String()
	return listener, "http://" + s.host + "/#t=" + s.ticket, nil
}

// redeem trades the window's one-time ticket for the run key.
func (s *Server) redeem(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	valid := s.ticket != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Opcode-Ticket")), []byte(s.ticket)) == 1
	if valid {
		s.ticket = ""
	}
	s.mu.Unlock()
	if !valid {
		http.Error(w, "ticket already used", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, http.StatusOK, map[string]string{"key": s.key})
}

// Serve runs until ctx ends, relaying service events to open windows.
func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	go s.relay(ctx)
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	stop := context.AfterFunc(ctx, func() { srv.Close() })
	defer stop()
	if err := srv.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Handler serves the page and the API.
func (s *Server) Handler() http.Handler {
	static, _ := fs.Sub(web, "web")
	files := http.FileServerFS(static)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("POST /api/sessions", s.create)
	mux.HandleFunc("GET /api/sessions/{id}", s.inProject(s.conversation))
	mux.HandleFunc("POST /api/sessions/{id}/prompt", s.inProject(s.prompt))
	mux.HandleFunc("POST /api/sessions/{id}/cancel", s.inProject(s.cancel))
	mux.HandleFunc("POST /api/sessions/{id}/queue/{item}", s.inProject(s.takeQueued))
	mux.HandleFunc("POST /api/sessions/{id}/permissions/{request}", s.inProject(s.decide))
	mux.HandleFunc("GET /api/events", s.events)
	s.routes(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != s.host {
			http.Error(w, "unknown host", http.StatusMisdirectedRequest)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+s.host {
			http.Error(w, "foreign origin", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			// The page loads only its own files: no network, no frames.
			w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
			files.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/key" {
			s.redeem(w, r)
			return
		}
		key := r.Header.Get("X-Opcode-Key")
		if subtle.ConstantTimeCompare([]byte(key), []byte(s.key)) != 1 {
			http.Error(w, "missing key", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		mux.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, status int, value any) {
	raw, err := tools.MarshalRedacted(value)
	if err != nil {
		status, raw = http.StatusInternalServerError, []byte(`{"error":"cannot encode"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(raw)
}

func fail(w http.ResponseWriter, status int, err error) {
	reply(w, status, map[string]string{"error": err.Error()})
}

func decode(r *http.Request, value any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	return d.Decode(value)
}

// State is what the frame shows before a conversation: where, with what.
type State struct {
	Workspace string         `json:"workspace"`
	Branch    string         `json:"branch"`
	Model     string         `json:"model"`
	Reasoning string         `json:"reasoning,omitempty"` // the effort, where the model reasons
	Context   int64          `json:"context"`
	Mode      string         `json:"mode"`
	Language  string         `json:"language"`
	Sessions  []SessionBrief `json:"sessions"`
	// Preferences the window honors: the reading width and whether tool steps
	// show one by one.
	ProseWidth  int  `json:"prose_width"`
	ShowProcess bool `json:"show_process"`
}

type SessionBrief struct {
	ID           string  `json:"id"`
	Title        string  `json:"title"`
	UpdatedAt    int64   `json:"updated_at"`
	MessageCount int64   `json:"message_count"`
	PromptTokens int64   `json:"prompt_tokens"`
	Cost         float64 `json:"cost"`
}

func brief(s session.Session) SessionBrief {
	return SessionBrief{s.ID, s.Title, s.UpdatedAt, s.MessageCount, s.PromptTokens, s.Cost}
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	model := s.app.CoderAgent.Model()
	name := model.APIModel
	if name == "" {
		name = string(model.ID)
	}
	cfg := config.Get()
	state := State{Workspace: fileutil.HomeRelative(s.app.Workspace()), Branch: fileutil.GitBranch(s.app.Workspace()), Model: name, Context: model.ContextWindow, Mode: cfg.Runtime.Defaults().Mode, Language: cfg.TUI.Language, Sessions: []SessionBrief{}, ProseWidth: cfg.TUI.ProseWidth, ShowProcess: cfg.Preferences.ProcessVisible()}
	if len(config.ModelWithProviderDefaults(model).ReasoningChoices()) > 0 {
		state.Reasoning = cmp.Or(cfg.Agents[config.AgentCoder].ReasoningEffort, "default")
	}
	list, err := s.projectSessions(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	slices.SortFunc(list, func(a, b session.Session) int { return int(b.UpdatedAt - a.UpdatedAt) })
	for _, item := range list {
		state.Sessions = append(state.Sessions, brief(item))
	}
	reply(w, http.StatusOK, state)
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Mode   string `json:"mode"`
		Policy string `json:"policy"`
	}
	if err := decode(r, &request); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := validateSettings(request.Mode, request.Policy); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	created, err := s.app.Sessions.Create(r.Context(), config.Text("Nova conversa", "New conversation"))
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	// Persist the project even if the composer chose the default mode.
	if _, err = s.app.Workflows.Resume(r.Context(), created.ID); err == nil {
		err = s.configure(r.Context(), created.ID, request.Mode, request.Policy)
	}
	if err != nil {
		if cleanup := s.app.Sessions.Delete(context.WithoutCancel(r.Context()), created.ID); cleanup != nil {
			fail(w, http.StatusInternalServerError, errors.Join(err, cleanup))
			return
		}
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, http.StatusCreated, brief(created))
}

func validateSettings(mode, policy string) error {
	if mode != "" && !workflow.Mode(mode).Valid() {
		return fmt.Errorf("unknown mode %q", mode)
	}
	switch permission.ApprovalPolicy(policy) {
	case "", permission.ApprovalPrompt, permission.ApprovalSandboxed, permission.ApprovalAuto:
		return nil
	case permission.ApprovalFull:
		return errors.New("full access is unavailable here")
	default:
		return fmt.Errorf("unknown approval policy %q", policy)
	}
}

// configure applies the composer's mode and approval policy to a session.
func (s *Server) configure(ctx context.Context, id, mode, policy string) error {
	if err := validateSettings(mode, policy); err != nil {
		return err
	}
	if mode != "" {
		if err := s.app.CoderAgent.SetMode(ctx, id, workflow.Mode(mode)); err != nil {
			return err
		}
	}
	if policy == "" {
		return nil
	}
	policies, ok := s.app.Permissions.(permission.ApprovalPolicies)
	if !ok {
		return nil
	}
	// Setting a policy revokes grants and denies pending requests; each prompt sends it.
	if policies.ApprovalPolicy(id) == permission.ApprovalPolicy(policy) {
		return nil
	}
	if s.app.CoderAgent != nil && s.app.CoderAgent.IsSessionBusy(id) {
		return agent.ErrSessionBusy
	}
	return policies.SetApprovalPolicy(id, permission.ApprovalPolicy(policy), s.app.Workspace())
}

// Step is one tool call as the transcript shows it.
type Step struct {
	Name    string `json:"name"`
	Target  string `json:"target"`
	State   string `json:"state"`             // ok, failed, running
	Added   int    `json:"added,omitempty"`   // lines an edit added
	Removed int    `json:"removed,omitempty"` // and removed
}

// Message is one transcript entry; assistant text arrives as rendered HTML.
type Message struct {
	ID       string   `json:"id"`
	Role     string   `json:"role"`
	Text     string   `json:"text,omitempty"`
	HTML     string   `json:"html,omitempty"`
	Steps    []Step   `json:"steps,omitempty"`
	Model    string   `json:"model,omitempty"`
	Seconds  int64    `json:"seconds,omitempty"`
	Cites    string   `json:"cites,omitempty"` // first explicit citation, used when the turn read no files
	Reads    []string `json:"reads,omitempty"` // successful reads by this entry, joined across pages in the window
	Finished bool     `json:"finished"`
}

// Conversation is one session's screen.
type Conversation struct {
	Session     SessionBrief  `json:"session"`
	Busy        bool          `json:"busy"`
	Messages    []Message     `json:"messages"`
	Before      string        `json:"before,omitempty"`
	Revision    string        `json:"revision,omitempty"`
	Keep        int           `json:"keep,omitempty"`
	Permissions []Approval    `json:"permissions"`
	Task        workflow.Task `json:"task"`
	Failure     string        `json:"failure,omitempty"`
	Question    any           `json:"question,omitempty"`
	Speed       float64       `json:"speed,omitempty"`      // tokens per second: live while streaming, else the last reply's
	SpeedLive   bool          `json:"speed_live,omitempty"` // measured on the reply still streaming
	Thinking    string        `json:"thinking,omitempty"`   // the reasoning streaming before the answer
	// The side panel's live parts: messages waiting for the run, and the
	// checks and background processes running now.
	Queued    []Queued  `json:"queued"`
	Processes []Running `json:"processes"`
}

// Queued is a message waiting for the run: its text, not its attachments.
type Queued struct {
	ID      string `json:"id"`
	Content string `json:"content"`
}

// Running is a process the side panel lists: a configured check (Check is
// its name) or a background process_start job.
type Running struct {
	Command string `json:"command"`
	Check   string `json:"check,omitempty"`
	Port    string `json:"port,omitempty"`
	Host    bool   `json:"host,omitempty"` // outside the sandbox, under Full access
	Seconds int64  `json:"seconds"`
}

// running lists the session's checks and background processes still running;
// a plain bash command shows in the transcript only, as in the terminal.
func (s *Server) running(id string) []Running {
	out := []Running{}
	if s.app.Processes == nil {
		return out
	}
	checks := config.CheckNames()
	for _, info := range s.app.Processes.List(id) {
		check, isCheck := checks[strings.TrimSpace(info.Command)]
		if !info.Running || !isCheck && !info.Background {
			continue
		}
		item := Running{Command: info.Command, Check: check, Host: info.Host, Seconds: int64(time.Since(info.StartedAt).Seconds())}
		if snapshot, err := s.app.Processes.Snapshot(id, info.ID); err == nil && !isCheck {
			item.Port = snapshot.Port()
		}
		out = append(out, item)
	}
	return out
}

// takeQueued takes a waiting message out of the queue and returns it, for the
// page to edit or drop.
func (s *Server) takeQueued(w http.ResponseWriter, r *http.Request) {
	control, ok := s.app.CoderAgent.(agent.QueueControl)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("no queue"))
		return
	}
	taken, err := control.TakeInstruction(r.PathValue("id"), r.PathValue("item"))
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, http.StatusOK, map[string]string{"content": taken.Content})
}

// Approval is a pending permission with its diff or command, if any.
type Approval struct {
	ID          string `json:"id"`
	Tool        string `json:"tool"`
	Description string `json:"description"`
	File        string `json:"file,omitempty"`
	Diff        string `json:"diff,omitempty"`
	Command     string `json:"command,omitempty"`
}

func (s *Server) conversation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	current, err := s.app.Sessions.Get(r.Context(), id)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	before, err := parseHistoryCursor(id, r.URL.Query().Get("before"))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	view := Conversation{Session: brief(current)}
	if before != nil {
		page, err := s.historyPage(r.Context(), id, before)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		view.Before, view.Messages = historyCursor(page), project(page.Messages)
		reply(w, http.StatusOK, view)
		return
	}
	view.Busy = s.app.CoderAgent.IsSessionBusy(id)
	if err := s.recentHistory(r.Context(), &view, r.URL.Query().Get("since")); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	view.Permissions = []Approval{}
	view.Queued = []Queued{}
	view.Processes = s.running(id)
	if control, ok := s.app.CoderAgent.(agent.QueueControl); ok {
		for _, item := range control.QueuedInstructions(id) {
			view.Queued = append(view.Queued, Queued{item.ID, item.Content})
		}
	}
	view.Task, _ = s.app.Workflows.Get(r.Context(), id)
	for i, file := range view.Task.FileChanges {
		view.Task.FileChanges[i].Path = relative(file.Path)
	}
	if q, ok := s.app.Questions.Pending(id); ok {
		view.Question = q
	}
	s.mu.Lock()
	view.Failure = s.failures[id]
	s.mu.Unlock()
	for _, request := range s.pending(id) {
		view.Permissions = append(view.Permissions, approval(request))
	}
	// The service enumerates a map. Keep the displayed choice stable on refresh.
	slices.SortFunc(view.Permissions, func(a, b Approval) int { return cmp.Compare(a.ID, b.ID) })
	// As in the terminal: measured live while the reply streams, the last
	// reply's rate when idle.
	if usage, ok := s.app.CoderAgent.(agent.UsageControl); ok {
		if metrics, err := usage.Usage(r.Context(), id); err == nil {
			switch {
			case view.Busy && metrics.StreamActive:
				if metrics.StreamSamples >= 2 && metrics.StreamSampleDurationNS >= int64(250*time.Millisecond) {
					view.Speed, view.SpeedLive = metrics.StreamSampleTokens*1e9/float64(metrics.StreamSampleDurationNS), true
				}
			case !view.Busy && metrics.LastOutputTokens > 0 && metrics.LastOutputDurationNS > 0:
				view.Speed = float64(metrics.LastOutputTokens) * 1e9 / float64(metrics.LastOutputDurationNS)
			}
		}
	}
	reply(w, http.StatusOK, view)
}

func (s *Server) pending(id string) []permission.PermissionRequest {
	if pending, ok := s.app.Permissions.(interface {
		PendingRequests(string) []permission.PermissionRequest
	}); ok {
		return pending.PendingRequests(id)
	}
	return nil
}

func approval(request permission.PermissionRequest) Approval {
	a := Approval{ID: request.ID, Tool: request.ToolName, Description: request.Description}
	if request.ToolName == tools.BashToolName && request.Action == "network" {
		a.Description = config.Text("Aprovar rede para este comando, incluindo serviços locais; a configuração global não será alterada.", "Approve network for this command, including local services; global settings will not change.")
	}
	switch params := request.Params.(type) {
	case tools.EditPermissionsParams:
		a.File, a.Diff = relative(params.FilePath), params.Diff
	case tools.WritePermissionsParams:
		a.File, a.Diff = relative(params.FilePath), params.Diff
	case tools.BashPermissionsParams:
		a.Command = params.Command
	}
	if a.File != "" {
		a.Description = strings.TrimSpace(strings.ReplaceAll(a.Description, filepath.Join(config.WorkingDirectory(), a.File), ""))
	}
	return a
}

// project turns stored messages into transcript entries: your prompts, the
// steps between them and the model's replies, rendered.
func project(messages []message.Message) []Message {
	return newRenderPass(nil).project(messages)
}

func (pass *renderPass) project(messages []message.Message) []Message {
	results := map[string]message.ToolResult{}
	for _, msg := range messages {
		for _, result := range msg.ToolResults() {
			results[result.ToolCallID] = result
		}
	}
	out := make([]Message, 0, len(messages))
	for _, msg := range messages {
		if msg.IsApplication() || msg.Role == message.Tool {
			continue
		}
		raw := msg.Content().String()
		text := strings.TrimSpace(raw)
		// A short cache key must not keep a large, mostly blank response alive.
		if len(raw) > 2*len(text) {
			text = strings.Clone(text)
		}
		entry := Message{ID: msg.ID, Role: string(msg.Role), Finished: msg.IsFinished()}
		switch msg.Role {
		case message.User:
			entry.Text = text
		case message.Assistant:
			pass.projectReply(&entry, msg, text, results)
		}
		if entry.Text != "" || entry.HTML != "" || len(entry.Steps) > 0 {
			out = append(out, entry)
		}
	}
	return out
}

func (pass *renderPass) projectReply(entry *Message, msg message.Message, text string, results map[string]message.ToolResult) {
	entry.HTML, entry.Cites = pass.renderReply(text, msg.IsFinished())
	entry.Model = string(msg.Model)
	if finish := msg.FinishPart(); finish != nil && msg.IsFinished() && finish.Time > msg.CreatedAt {
		entry.Seconds = finish.Time - msg.CreatedAt
	}
	var reads agent.ReadSources
	for _, call := range msg.ToolCalls() {
		entry.Steps = append(entry.Steps, projectStep(call, results, &reads))
	}
	entry.Reads = reads.Paths
}

func projectStep(call message.ToolCall, results map[string]message.ToolResult, reads *agent.ReadSources) Step {
	var args struct {
		FilePath                           string `json:"file_path"`
		Path, Command, Pattern, Query, URL string
	}
	_ = json.Unmarshal([]byte(call.Input), &args)
	path := cmp.Or(args.FilePath, args.Path)
	step := Step{Name: call.Name, State: "ok"}
	if path != "" {
		step.Target = relative(path)
		if filepath.IsAbs(step.Target) {
			step.Target = filepath.Base(step.Target)
		}
	} else {
		step.Target = strings.Join(strings.Fields(cmp.Or(args.Command, args.Pattern, args.Query, args.URL)), " ")
	}
	result, done := results[call.ID]
	switch {
	case !done:
		step.State = "running"
	case result.IsError:
		step.State = "failed"
	default:
		reads.Add(call.Name, path)
		if result.Metadata == "" {
			return step
		}
		// Edits report their line counts in the result's metadata.
		var lines struct {
			Additions int `json:"additions"`
			Removals  int `json:"removals"`
		}
		if json.Unmarshal([]byte(result.Metadata), &lines) == nil {
			step.Added, step.Removed = lines.Additions, lines.Removals
		}
	}
	return step
}

// Each pass retains just the finished replies visible on this page.
const renderBudget = 4 << 20

type renderedReply struct{ html, cite string }
type renderPass struct {
	previous, current map[string]renderedReply
	bytes             int
}

func newRenderPass(previous map[string]renderedReply) *renderPass {
	return &renderPass{previous: previous, current: make(map[string]renderedReply)}
}

// GFM, as models write it: tables, strikethrough, task lists and bare links.
var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

// renderReply is a reply's HTML and its first citation ("store.go:45").
// Only finished replies are kept: each streamed prefix would evict them.
func (pass *renderPass) renderReply(text string, finished bool) (string, string) {
	if text == "" {
		return "", ""
	}
	if reply, ok := pass.current[text]; ok {
		return reply.html, reply.cite
	}
	reply, ok := pass.previous[text]
	if !ok {
		reply = renderMarkdown(text)
	}
	if finished && reply.html != "" {
		size := len(text) + len(reply.html) + len(reply.cite)
		if size <= renderBudget-pass.bytes {
			pass.current[text] = reply
			pass.bytes += size
		}
	}
	return reply.html, reply.cite
}

func renderMarkdown(text string) renderedReply {
	var html bytes.Buffer
	// Goldmark leaves raw HTML out unless asked, so model text cannot inject markup.
	if markdown.Convert([]byte(text), &html) != nil {
		return renderedReply{}
	}
	cite := ""
	if cites := agent.SourceCitations(text); len(cites) > 0 && cites[0].StartLine > 0 {
		cite = fmt.Sprintf("%s:%d", filepath.Base(cites[0].Path), cites[0].StartLine)
	}
	return renderedReply{html.String(), cite}
}

func (s *Server) prompt(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Text   string `json:"text"`
		Mode   string `json:"mode"`
		Policy string `json:"policy"`
	}
	if err := decode(r, &request); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	text := strings.TrimSpace(request.Text)
	if text == "" || len(text) > 32000 {
		fail(w, http.StatusBadRequest, errors.New("message must have 1–32000 bytes"))
		return
	}
	id := r.PathValue("id")
	if err := s.configure(r.Context(), id, request.Mode, request.Policy); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	delete(s.failures, id)
	s.mu.Unlock()
	// The run outlives this request; its progress reaches the window as events.
	_, queued, err := s.app.CoderAgent.Submit(context.WithoutCancel(r.Context()), id, text)
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, http.StatusAccepted, map[string]bool{"queued": queued})
}

func (s *Server) cancel(w http.ResponseWriter, r *http.Request) {
	s.app.CoderAgent.Cancel(r.PathValue("id"))
	reply(w, http.StatusOK, map[string]bool{"cancelled": true})
}

// decide answers a pending approval: once, for this scope in the session,
// or deny. Only a request still pending for this session can be answered.
func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Decision string `json:"decision"`
	}
	if err := decode(r, &request); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	id, requestID := r.PathValue("id"), r.PathValue("request")
	requests := s.pending(id)
	index := slices.IndexFunc(requests, func(p permission.PermissionRequest) bool { return p.ID == requestID })
	if index < 0 {
		fail(w, http.StatusNotFound, errors.New("no such pending approval"))
		return
	}
	pending := requests[index]
	switch request.Decision {
	case "once":
		s.app.Permissions.Grant(pending)
	case "session":
		s.app.Permissions.GrantPersistent(pending)
	case "deny":
		s.app.Permissions.Deny(pending)
	default:
		fail(w, http.StatusBadRequest, errors.New("decision must be once, session or deny"))
		return
	}
	reply(w, http.StatusOK, map[string]string{"decision": request.Decision})
}

// events streams the IDs of sessions that changed; the window reloads them.
// A fetch stream, not EventSource, so the key can travel in a header.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		fail(w, http.StatusInternalServerError, errors.New("streaming unsupported"))
		return
	}
	feed := make(chan string, 64)
	s.mu.Lock()
	s.feeds[feed] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.feeds, feed)
		s.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	beat := time.NewTicker(15 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case id := <-feed:
			fmt.Fprintf(w, "data: %s\n\n", id)
		case <-beat.C:
			fmt.Fprint(w, ": beat\n\n")
		}
		flusher.Flush()
	}
}

// relay forwards service events to every open stream as a session ID.
func (s *Server) relay(ctx context.Context) {
	messages := s.app.Messages.Subscribe(ctx)
	sessions := s.app.Sessions.Subscribe(ctx)
	permissions := s.app.Permissions.Subscribe(ctx)
	agents := s.app.CoderAgent.Subscribe(ctx)
	for {
		var id string
		select {
		case <-ctx.Done():
			return
		case event, ok := <-messages:
			if !ok {
				return
			}
			id = event.Payload.SessionID
		case event, ok := <-sessions:
			if !ok {
				return
			}
			id = event.Payload.ID
		case event, ok := <-permissions:
			if !ok {
				return
			}
			id = event.Payload.SessionID
		case event, ok := <-agents:
			if !ok {
				return
			}
			id = s.agentEventSession(event.Payload)
		}
		if s.app.Workflows.Owns(ctx, id) {
			s.broadcast(id)
		}
	}
}
func (s *Server) agentEventSession(payload agent.AgentEvent) string {
	id := payload.SessionID
	if id == "" {
		id = payload.Message.SessionID
	}
	if err := payload.Error; err != nil && !errors.Is(err, agent.ErrRequestCancelled) && id != "" {
		s.mu.Lock()
		s.failures[id] = tools.RedactCredentials(strings.Join(strings.Fields(err.Error()), " "))
		s.mu.Unlock()
	}
	return id
}
func (s *Server) broadcast(id string) {
	s.mu.Lock()
	for feed := range s.feeds {
		select {
		case feed <- id:
		default: // a slow window catches up on its next reload
		}
	}
	s.mu.Unlock()
}

func relative(path string) string {
	if path == "" {
		return ""
	}
	path = filepath.Clean(path)
	if filepath.IsAbs(path) && config.Get() != nil {
		if rel, err := filepath.Rel(config.WorkingDirectory(), path); err == nil && filepath.IsLocal(rel) {
			path = rel
		}
	}
	return filepath.ToSlash(path)
}
