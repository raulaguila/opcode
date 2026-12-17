package desktop

import (
	"database/sql"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/raulaguila/opcode/internal/app"
	"github.com/raulaguila/opcode/internal/db"
	"github.com/raulaguila/opcode/internal/interaction"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/raulaguila/opcode/internal/workflow"
)

func auditCheck(t testing.TB, err error) {
	if err != nil {
		t.Fatal(err)
	}
}

func historyServer(t testing.TB, size int) *Server {
	root := t.TempDir()
	conn, e := sql.Open("sqlite3", root+"/audit.db")
	auditCheck(t, e)
	t.Cleanup(func() { conn.Close() })
	migrations, e := fs.Sub(db.FS, "migrations")
	auditCheck(t, e)
	provider, e := goose.NewProvider(goose.DialectSQLite3, conn, migrations)
	auditCheck(t, e)
	_, e = provider.Up(t.Context())
	auditCheck(t, e)
	_, e = conn.Exec("INSERT INTO sessions(id,title,created_at,updated_at) VALUES('s','Audit',1,1)")
	auditCheck(t, e)
	tx, e := conn.Begin()
	auditCheck(t, e)
	writer := message.NewService(db.New(tx))
	for i := range size {
		role := message.User
		if i%2 == 1 {
			role = message.Assistant
		}
		parts := []message.ContentPart{message.TextContent{Text: fmt.Sprintf("Reply %06d **content** ", i) + strings.Repeat("text ", 100)}}
		if role == message.Assistant {
			parts = append(parts, message.Finish{Reason: "stop"})
		}
		_, e := writer.Create(t.Context(), "s", message.CreateMessageParams{Role: role, Parts: parts})
		auditCheck(t, e)
	}
	auditCheck(t, tx.Commit())
	q := db.New(conn)
	store := workflow.New(conn, root, "")
	_, e = store.Resume(t.Context(), "s")
	auditCheck(t, e)
	return &Server{app: &app.App{
		Sessions: session.NewService(q), Messages: message.NewService(q),
		Workflows: store, Questions: interaction.NewQuestions(),
		CoderAgent: &routeAgent{busy: true},
	}, host: "127.0.0.1:4000", key: "test"}
}

func auditSession(t testing.TB, size int) func() int {
	s := historyServer(t, size)
	handler := s.Handler()
	r := httptest.NewRequest("GET", "http://"+s.host+"/api/sessions/s", nil)
	r.Header.Set("X-Opcode-Key", s.key)
	return func() int {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r.Clone(r.Context()))
		if w.Code != 200 || w.Body.Len() < min(size, 100)*500 {
			t.Fatal(w.Code, w.Body.Len())
		}
		return w.Body.Len()
	}
}

func BenchmarkAuditReload(b *testing.B) {
	for _, n := range []int{100, 1000, 3000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			run := auditSession(b, n)
			size := run()
			b.ResetTimer()
			for range b.N {
				run()
			}
			b.ReportMetric(float64(size), "response-B")
		})
	}
}

func BenchmarkAuditReads(b *testing.B) {
	for _, n := range []int{10, 50, 100, 200} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var history []message.Message
			for i := range n {
				id := fmt.Sprint(i)
				call := message.ToolCall{ID: id, Name: "view", Input: fmt.Sprintf(`{"file_path":"src/file%05d.go"}`, i), Finished: true}
				history = append(history, message.Message{Role: message.Assistant, Parts: []message.ContentPart{call}}, message.Message{Role: message.Tool, Parts: []message.ContentPart{message.ToolResult{ToolCallID: id}}})
			}
			b.ResetTimer()
			for range b.N {
				if len(project(history)) != n {
					b.Fatal("missing steps")
				}
			}
		})
	}
}
