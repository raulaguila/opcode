package desktop

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/raulaguila/opcode/internal/app"
	"github.com/raulaguila/opcode/internal/db"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/raulaguila/opcode/internal/workflow"
	"github.com/stretchr/testify/require"
)

type auditSessions struct {
	session.Service
	count   int
	created int
}

func (s *auditSessions) Create(context.Context, string) (session.Session, error) {
	s.count++
	s.created++
	return session.Session{ID: "test"}, nil
}
func (s *auditSessions) Delete(context.Context, string) error { s.count--; return nil }

func TestAuditRejectBeforeCreating(t *testing.T) {
	sessions := &auditSessions{}
	s := &Server{app: &app.App{Sessions: sessions}, key: "k", host: "127.0.0.1:4000"}
	for _, body := range []string{`{"mode":"unknown"}`, `{"policy":"unknown"}`, `{"policy":"full"}`} {
		require.Equal(t, 400, route(s, "POST", "/api/sessions", body).Code)
	}
	require.Zero(t, sessions.created)
	s.app.Workflows = workflow.New(nil, t.TempDir(), workflow.Execute)
	s.app.CoderAgent = &refuseMode{}
	require.Equal(t, 400, route(s, "POST", "/api/sessions", `{"mode":"plan"}`).Code)
	require.Equal(t, 1, sessions.created)
	require.Zero(t, sessions.count, "persisted sessions after rejection")
}

type refuseMode struct{ routeAgent }

func (*refuseMode) SetMode(context.Context, string, workflow.Mode) error {
	return errors.New("mode unavailable")
}

func TestAuditWorkspacePreview(t *testing.T) {
	ctx := t.Context()
	conn, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "desktop.db"))
	require.NoError(t, err)
	defer conn.Close()
	goose.SetBaseFS(db.FS)
	require.NoError(t, goose.SetDialect("sqlite3"))
	require.NoError(t, goose.Up(conn, "migrations"))
	q := db.New(conn)
	sessions := session.NewService(q)
	msgs := message.NewService(q)
	a, b := workflow.New(conn, t.TempDir(), workflow.Execute), workflow.New(conn, t.TempDir(), workflow.Execute)
	sess, err := sessions.Create(ctx, "workspace A")
	require.NoError(t, err)
	_, err = a.SetMode(ctx, sess.ID, workflow.Plan)
	require.NoError(t, err)
	_, err = msgs.Create(ctx, sess.ID, message.CreateMessageParams{Role: message.User, Parts: []message.ContentPart{message.TextContent{Text: "workspace-A-sample"}}})
	require.NoError(t, err)
	_, err = b.Get(ctx, sess.ID)
	require.ErrorContains(t, err, "another project")
	s := &Server{app: &app.App{Sessions: sessions, Messages: msgs, Workflows: b}, key: "k", host: "127.0.0.1:4000"}
	w := route(s, "GET", "/api/sessions/"+sess.ID+"/preview", "")
	require.Equal(t, 404, w.Code)
	require.NotContains(t, w.Body.String(), "workspace-A-sample")
	for _, path := range []string{"", "?before=x"} {
		require.Equal(t, 404, route(s, "GET", "/api/sessions/"+sess.ID+path, "").Code)
	}
	for _, path := range []string{"/rename", "/export", "/prompt", "/archive"} {
		require.Equal(t, 404, route(s, "POST", "/api/sessions/"+sess.ID+path, "{}").Code)
	}
	legacy, err := sessions.Create(ctx, "unbound")
	require.NoError(t, err)
	require.Equal(t, 404, route(s, "GET", "/api/sessions/"+legacy.ID+"/preview", "").Code)
	list, err := s.projectSessions(ctx)
	require.NoError(t, err)
	require.Empty(t, list)
	s.app.Workflows = a
	list, err = s.projectSessions(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Contains(t, route(s, "GET", "/api/sessions/"+sess.ID+"/preview", "").Body.String(), "workspace-A-sample")
}

func TestAuditJSONRedaction(t *testing.T) {
	w := httptest.NewRecorder()
	reply(w, 200, map[string]string{"message": "Documentation: -----BEGIN PRIVATE KEY-----", "next": "other field"})
	require.True(t, json.Valid(w.Body.Bytes()), "response: %s", w.Body.String())
	require.JSONEq(t, `{"message":"Documentation: [redacted]","next":"other field"}`, w.Body.String())
}
