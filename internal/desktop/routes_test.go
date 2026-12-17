package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/raulaguila/opcode/internal/app"
	"github.com/raulaguila/opcode/internal/llm/agent"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/raulaguila/opcode/internal/workflow"
	"github.com/stretchr/testify/require"
)

type routeSessions struct {
	session.Service
	saved []session.Session
}

type changingApprovals struct {
	permission.Service
	calls   int
	granted string
}

func (a *changingApprovals) PendingRequests(id string) []permission.PermissionRequest {
	a.calls++
	first := permission.PermissionRequest{SessionID: id, ID: "first"}
	second := permission.PermissionRequest{SessionID: id, ID: "second"}
	if a.calls == 1 {
		return []permission.PermissionRequest{first, second}
	}
	return []permission.PermissionRequest{second, first}
}

func (a *changingApprovals) Grant(p permission.PermissionRequest) { a.granted = p.ID }

func TestDecisionUsesOneSnapshotOfPendingApprovals(t *testing.T) {
	approvals := &changingApprovals{}
	s := &Server{app: &app.App{Workflows: routeStore(t), Permissions: approvals}, key: "k", host: "127.0.0.1:4000"}
	w := route(s, http.MethodPost, "/api/sessions/s/permissions/first", `{"decision":"once"}`)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "first", approvals.granted)
	require.Equal(t, 1, approvals.calls)
}

func (s *routeSessions) Get(_ context.Context, id string) (session.Session, error) {
	return session.Session{ID: id, Title: "old"}, nil
}
func (s *routeSessions) Rename(_ context.Context, id, title string) (session.Session, error) {
	current := session.Session{ID: id, Title: title}
	s.saved = append(s.saved, current)
	return current, nil
}

type routeAgent struct {
	agent.Service
	busy      bool
	compacted int
}

func (a *routeAgent) IsSessionBusy(string) bool { return a.busy }
func (a *routeAgent) ContextStatus(context.Context, string) (agent.ContextStatus, error) {
	return agent.ContextStatus{ContextWindow: 1000, EstimatedInputTokens: 900}, nil
}
func (a *routeAgent) CompactContext(context.Context, string) (agent.ContextStatus, error) {
	a.compacted++
	return agent.ContextStatus{ContextWindow: 1000, EstimatedInputTokens: 300, CompactedMessages: 4, Fits: true}, nil
}

func routeStore(t *testing.T) *workflow.Store {
	store := workflow.New(nil, t.TempDir(), workflow.Execute)
	_, err := store.Resume(t.Context(), "s")
	require.NoError(t, err)
	return store
}

func route(s *Server, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+s.host+path, strings.NewReader(body))
	r.Host = s.host
	r.Header.Set("X-Opcode-Key", s.key)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func TestManagingRoutesRefuseARunningConversation(t *testing.T) {
	sessions, coder := &routeSessions{}, &routeAgent{busy: true}
	s := &Server{app: &app.App{Workflows: routeStore(t), Sessions: sessions, CoderAgent: coder}, key: "k", host: "127.0.0.1:4000", feeds: map[chan string]struct{}{}, failures: map[string]string{}}
	require.Equal(t, http.StatusConflict, route(s, http.MethodPost, "/api/sessions/s/rename", `{"title":"new"}`).Code)
	require.Equal(t, http.StatusConflict, route(s, http.MethodPost, "/api/sessions/s/context", `{}`).Code)
	require.Empty(t, sessions.saved)
	require.Zero(t, coder.compacted)

	coder.busy = false
	require.Equal(t, http.StatusBadRequest, route(s, http.MethodPost, "/api/sessions/s/rename", `{"title":"  "}`).Code, "a blank title is refused")
	require.Equal(t, http.StatusBadRequest, route(s, http.MethodPost, "/api/sessions/s/rename", `{"title":"x","extra":1}`).Code, "unknown fields are refused")
	require.Equal(t, http.StatusOK, route(s, http.MethodPost, "/api/sessions/s/rename", `{"title":" new "}`).Code)
	require.Equal(t, "new", sessions.saved[0].Title)
}

func TestContextRouteMeasuresAndCompacts(t *testing.T) {
	coder := &routeAgent{}
	s := &Server{app: &app.App{Workflows: routeStore(t), Sessions: &routeSessions{}, CoderAgent: coder}, key: "k", host: "127.0.0.1:4000", feeds: map[chan string]struct{}{}, failures: map[string]string{}}
	var status agent.ContextStatus
	require.NoError(t, json.Unmarshal(route(s, http.MethodGet, "/api/sessions/s/context", "").Body.Bytes(), &status))
	require.Equal(t, int64(900), status.EstimatedInputTokens)
	require.Zero(t, coder.compacted, "reading does not compact")
	require.NoError(t, json.Unmarshal(route(s, http.MethodPost, "/api/sessions/s/context", `{}`).Body.Bytes(), &status))
	require.Equal(t, 4, status.CompactedMessages)
	require.Equal(t, 1, coder.compacted)
}

func TestStreamingRepliesAreNotCached(t *testing.T) {
	pass := newRenderPass(nil)
	pass.renderReply("part", false)
	pass.renderReply("whole reply", true)
	require.NotContains(t, pass.current, "part")
	require.Contains(t, pass.current, "whole reply")
}

func TestRepliesRenderTablesButNoRawHTML(t *testing.T) {
	html, _ := newRenderPass(nil).renderReply("| a | b |\n|---|---|\n| 1 | ~~2~~ |\n\n<script>alert(1)</script>", false)
	require.Contains(t, html, "<table>")
	require.Contains(t, html, "<del>2</del>")
	require.NotContains(t, html, "<script>")
}

func TestLongConversationRepliesStayRendered(t *testing.T) {
	pass := newRenderPass(nil)
	for range 2 {
		pass = newRenderPass(pass.current)
		for i := range 700 {
			pass.renderReply(fmt.Sprint("reply ", i), true)
		}
	}
	require.Len(t, pass.current, 700)
	// A new pass keeps only replies it actually saw, even without misses.
	next := newRenderPass(pass.current)
	next.renderReply("reply 1", true)
	require.Len(t, next.current, 1)
	next.bytes = renderBudget
	next.renderReply("reply 2", true)
	require.Len(t, next.current, 1)
}

func TestHistoryCacheDropsPreviousConversation(t *testing.T) {
	var cache historyCache
	view := Conversation{Session: SessionBrief{ID: "one"}}
	cache.update(&view, []message.Message{{Role: message.Assistant, Parts: []message.ContentPart{message.TextContent{Text: "private"}, message.Finish{Reason: "stop"}}}}, "", historyStamp{})
	require.Len(t, cache.replies, 1)
	other := Conversation{Session: SessionBrief{ID: "two"}}
	cache.update(&other, []message.Message{{Role: message.User, Parts: []message.ContentPart{message.TextContent{Text: "new"}}}}, view.Revision, historyStamp{})
	require.Empty(t, cache.replies)
	require.Zero(t, other.Keep)
	require.Equal(t, "new", other.Messages[0].Text)
}

func TestConversationPageAndDelta(t *testing.T) {
	s := historyServer(t, 205)
	load := func(query string) Conversation {
		w := route(s, http.MethodGet, "/api/sessions/s"+query, "")
		require.Equal(t, http.StatusOK, w.Code)
		var c Conversation
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &c))
		return c
	}
	first := load("")
	require.NotEmpty(t, first.Before)
	require.LessOrEqual(t, len(first.Messages), historyPageSize)
	all := first.Messages
	for cursor := first.Before; cursor != ""; {
		older := load("?before=" + cursor)
		require.NotEmpty(t, older.Messages)
		require.NotEqual(t, cursor, older.Before)
		all = append(older.Messages, all...)
		cursor = older.Before
	}
	full, err := s.app.Messages.List(t.Context(), "s")
	require.NoError(t, err)
	require.Len(t, full, 205)
	require.Equal(t, project(full), all)
	refreshed := s.history.refreshed
	same := load("?since=" + first.Revision)
	require.Equal(t, first.Before, same.Before)
	require.Equal(t, refreshed, s.history.refreshed)
	require.Equal(t, len(first.Messages), same.Keep)
	require.Empty(t, same.Messages)
	stale := load("?since=" + first.Revision)
	require.Zero(t, stale.Keep)
	require.Equal(t, first.Messages, stale.Messages)
	last := full[len(full)-1]
	last.Parts = []message.ContentPart{message.TextContent{Text: "revised"}}
	require.NoError(t, s.app.Messages.Update(t.Context(), last))
	delta := load("?since=" + stale.Revision)
	require.Equal(t, len(first.Messages)-1, delta.Keep)
	require.Len(t, delta.Messages, 1)
	require.Equal(t, "revised", delta.Messages[0].Text)
	require.Equal(t, http.StatusBadRequest, route(s, http.MethodGet, "/api/sessions/s?before=bad", "").Code)
	_, err = parseHistoryCursor("other", first.Before)
	require.Error(t, err)
}

func TestHistoryReuseInvalidation(t *testing.T) {
	s := historyServer(t, 1)
	coder := s.app.CoderAgent.(*routeAgent)
	store := s.app.Messages
	var rev string
	load := func() Conversation {
		w := route(s, http.MethodGet, "/api/sessions/s?since="+rev, "")
		require.Equal(t, http.StatusOK, w.Code)
		var c Conversation
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &c))
		rev = c.Revision
		require.NotEmpty(t, rev)
		return c
	}
	require.Len(t, load().Messages, 1)
	msg, err := store.Create(t.Context(), "s", message.CreateMessageParams{Role: message.Assistant, Parts: []message.ContentPart{message.ReasoningContent{Thinking: "working"}}})
	require.NoError(t, err)
	require.Equal(t, "working", load().Thinking)
	coder.busy = false
	require.Empty(t, load().Thinking)
	coder.busy = true
	require.Equal(t, "working", load().Thinking)
	msg.Parts = []message.ContentPart{message.TextContent{Text: "streamed"}}
	store.(message.StreamPublisher).PublishUpdate(msg)
	live := load()
	require.Empty(t, live.Thinking)
	require.Len(t, live.Messages, 1)
	require.Contains(t, live.Messages[0].HTML, "streamed")
	msg.Parts = []message.ContentPart{message.TextContent{Text: "saved"}, message.Finish{Reason: "stop"}}
	require.NoError(t, store.Update(t.Context(), msg))
	require.Contains(t, load().Messages[0].HTML, "saved")
	require.NoError(t, store.Delete(t.Context(), msg.ID))
	gone := load()
	require.Equal(t, 1, gone.Keep)
	require.Empty(t, gone.Messages)
	old := time.Now().Add(-time.Minute)
	s.history.refreshed = old
	load()
	require.True(t, s.history.refreshed.After(old))
}

type queueAgent struct {
	routeAgent
	queued []agent.QueuedInstruction
}

func (a *queueAgent) QueuedInstructions(string) []agent.QueuedInstruction { return a.queued }
func (a *queueAgent) SendNow(string) (int, error)                         { return 0, nil }
func (a *queueAgent) TakeInstruction(_ string, id string) (agent.QueuedInstruction, error) {
	for i, item := range a.queued {
		if item.ID == id {
			a.queued = append(a.queued[:i], a.queued[i+1:]...)
			return item, nil
		}
	}
	return agent.QueuedInstruction{}, fmt.Errorf("not queued")
}

func TestTheQueueRouteTakesAMessageOnce(t *testing.T) {
	coder := &queueAgent{queued: []agent.QueuedInstruction{{ID: "q1", Content: "também exporte o total"}}}
	s := &Server{app: &app.App{Workflows: routeStore(t), Sessions: &routeSessions{}, CoderAgent: coder}, key: "k", host: "127.0.0.1:4000", feeds: map[chan string]struct{}{}, failures: map[string]string{}}
	w := route(s, http.MethodPost, "/api/sessions/s/queue/q1", `{}`)
	require.Equal(t, http.StatusOK, w.Code)
	require.JSONEq(t, `{"content":"também exporte o total"}`, w.Body.String())
	require.Equal(t, http.StatusConflict, route(s, http.MethodPost, "/api/sessions/s/queue/q1", `{}`).Code, "a message is taken once")
}

func TestPreviewAndHistoryAcrossLongToolTurn(t *testing.T) {
	s := historyServer(t, 2)
	store := s.app.Messages
	create := func(role message.MessageRole, parts ...message.ContentPart) {
		_, err := store.Create(t.Context(), "s", message.CreateMessageParams{Role: role, Parts: parts})
		require.NoError(t, err)
	}
	create(message.User, message.TextContent{Text: "question"})
	for i := range 52 {
		id := fmt.Sprint(i)
		create(message.Assistant, message.ToolCall{ID: id, Name: "view", Input: fmt.Sprintf(`{"file_path":"file%d.go"}`, i), Finished: true})
		create(message.Tool, message.ToolResult{ToolCallID: id})
	}
	create(message.Assistant, message.TextContent{Text: "answer"})
	turn, err := s.lastTurn(t.Context(), "s")
	require.NoError(t, err)
	require.Len(t, turn, 106)
	require.Equal(t, "question", turn[0].Content().Text)
	require.Equal(t, "answer", turn[len(turn)-1].Content().Text)
	page, err := s.historyPage(t.Context(), "s", nil)
	require.NoError(t, err)
	require.True(t, page.More)
	require.LessOrEqual(t, len(page.Messages), historyPageSize)
	previous, err := s.historyPage(t.Context(), "s", page.Before)
	require.NoError(t, err)
	require.False(t, previous.More)
	all, err := store.List(t.Context(), "s")
	require.NoError(t, err)
	entries := append(project(previous.Messages), project(page.Messages)...)
	require.Equal(t, project(all), entries)
	require.Equal(t, []string{"file0.go"}, entries[3].Reads)
	require.Equal(t, []string{"file51.go"}, entries[len(entries)-2].Reads)
}
