package desktop

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/stretchr/testify/require"
)

func TestCommandNetworkApprovalShowsNetworkScope(t *testing.T) {
	view := approval(permission.PermissionRequest{ID: "network", ToolName: tools.BashToolName, Action: "network", Params: tools.BashPermissionsParams{Command: "go test ./...", Network: true}})
	require.Contains(t, view.Description, config.Text("Aprovar rede", "Approve network"))
	require.Contains(t, view.Description, config.Text("serviços locais", "local services"))
	require.Equal(t, "go test ./...", view.Command)
}

func TestHandlerRefusesForeignHostOriginAndMissingKey(t *testing.T) {
	s := &Server{key: "secret", host: "127.0.0.1:4000", feeds: map[chan string]struct{}{}, failures: map[string]string{}}
	call := func(host, origin, key, path string) int {
		r := httptest.NewRequest(http.MethodGet, "http://"+host+path, nil)
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if key != "" {
			r.Header.Set("X-Opcode-Key", key)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w.Code
	}
	require.Equal(t, http.StatusMisdirectedRequest, call("evil.example:4000", "", "secret", "/api/state"), "a rebound host name is refused")
	require.Equal(t, http.StatusForbidden, call("127.0.0.1:4000", "http://evil.example", "secret", "/api/state"), "another origin is refused")
	require.Equal(t, http.StatusUnauthorized, call("127.0.0.1:4000", "", "", "/api/state"), "the API needs the key")
	require.Equal(t, http.StatusUnauthorized, call("127.0.0.1:4000", "", "wrong", "/api/state"))
	require.Equal(t, http.StatusOK, call("127.0.0.1:4000", "", "", "/"), "the page itself carries no data")
}

func TestProjectFoldsToolResultsAndRendersRepliesWithoutRawHTML(t *testing.T) {
	messages := []message.Message{
		{ID: "u", Role: message.User, Parts: []message.ContentPart{message.TextContent{Text: "Adicione Remove"}}},
		{ID: "a1", Role: message.Assistant, Parts: []message.ContentPart{
			message.ToolCall{ID: "c1", Name: "view", Input: `{"file_path":"/w/store.go"}`, Finished: true},
			message.ToolCall{ID: "c2", Name: "edit", Input: `{"file_path":"/w/store.go"}`, Finished: true},
			message.ToolCall{ID: "c3", Name: "bash", Input: `{"command":"go  test ./..."}`, Finished: true},
		}},
		{ID: "r", Role: message.Tool, Parts: []message.ContentPart{message.ToolResult{ToolCallID: "c1"}, message.ToolResult{ToolCallID: "c2", IsError: true}}},
		{ID: "a2", Role: message.Assistant, Parts: []message.ContentPart{message.TextContent{Text: "**feito** <script>x()</script>"}}},
	}
	out := project(messages)
	require.Len(t, out, 3)
	require.Equal(t, []Step{{Name: "view", Target: "store.go", State: "ok"}, {Name: "edit", Target: "store.go", State: "failed"}, {Name: "bash", Target: "go test ./...", State: "running"}}, out[1].Steps)
	require.Contains(t, out[2].HTML, "<strong>feito</strong>")
	require.NotContains(t, out[2].HTML, "<script>")
}

func TestConnectionFormRefusesAChangedIDBadNumbersAndMissingVariable(t *testing.T) {
	_, _, err := form{OriginalID: "ollama", ID: "other", Auth: "none"}.profile()
	require.Error(t, err, "an existing connection keeps its ID")
	_, _, err = form{ID: "", Auth: "none"}.profile()
	require.Error(t, err)
	_, _, err = form{ID: "x", Auth: "none", Context: "-1"}.profile()
	require.Error(t, err)
	_, _, err = form{ID: "x", Auth: "environment", Enabled: true}.profile()
	require.Error(t, err, "an active connection needs its key variable")
	id, p, err := form{ID: "x", Name: "X", Backend: "openai", Auth: "environment", Env: "OPENAI_API_KEY", Enabled: true, Output: "2048"}.profile()
	require.NoError(t, err)
	require.Equal(t, "x", id)
	require.Equal(t, "OPENAI_API_KEY", p.APIKeyEnv)
	require.Equal(t, int64(2048), p.DefaultMaxTokens)
	require.Empty(t, p.APIKey)
}

func TestWindowTicketTradesForTheKeyOnlyOnce(t *testing.T) {
	s := &Server{key: "secret", ticket: "ticket", host: "127.0.0.1:4000", feeds: map[chan string]struct{}{}, failures: map[string]string{}}
	redeem := func(ticket string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4000/api/key", nil)
		r.Header.Set("X-Opcode-Ticket", ticket)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	require.Equal(t, http.StatusUnauthorized, redeem("wrong").Code)
	first := redeem("ticket")
	require.Equal(t, http.StatusOK, first.Code)
	require.Contains(t, first.Body.String(), `"secret"`)
	require.Equal(t, http.StatusUnauthorized, redeem("ticket").Code, "a ticket seen in a process listing is already spent")
	listener, url, err := s.Listen()
	require.NoError(t, err)
	listener.Close()
	require.NotContains(t, url, "secret", "the run key never appears in the URL")
}

func TestStepTargetsPreserveDirectoriesAndReadStatus(t *testing.T) {
	calls := []message.ContentPart{
		message.ToolCall{ID: "a", Name: "edit", Input: `{"file_path":"./app/config.go"}`},
		message.ToolCall{ID: "b", Name: "write", Input: `{"path":"lib/config.go"}`},
		message.ToolCall{ID: "c", Name: "read_lines", Input: `{"path":"app/config.go"}`},
		message.ToolCall{ID: "d", Name: "view", Input: `{"file_path":"lib/config.go"}`},
		message.ToolCall{ID: "e", Name: "view", Input: `{"file_path":"pending.go"}`},
	}
	out := project([]message.Message{{Role: message.Assistant, Parts: calls}, {Role: message.Tool, Parts: []message.ContentPart{
		message.ToolResult{ToolCallID: "c"}, message.ToolResult{ToolCallID: "d", IsError: true},
	}}})
	require.Equal(t, "app/config.go", out[0].Steps[0].Target)
	require.Equal(t, "lib/config.go", out[0].Steps[1].Target)
	require.Equal(t, []string{"app/config.go"}, out[0].Reads)
}
