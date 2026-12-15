package delegation

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func request(h http.Handler, addr, token, body string) *httptest.ResponseRecorder {
	method := "POST"
	if body == "" {
		method = "GET"
	}
	r := httptest.NewRequest(method, addr, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestStreamableHTTP(t *testing.T) {
	d, _ := fixture(t)
	key := strings.Repeat("k", 32)
	t.Setenv("OPCODE_MCP_TOKEN", key)
	h, err := d.httpHandler()
	require.NoError(t, err)
	const addr = "http://127.0.0.1:4097/mcp"
	require.Equal(t, 401, request(h, addr, "wrong", "{}").Code)
	require.Equal(t, 404, request(h, addr+"/other", key, "{}").Code)
	require.Equal(t, 403, request(h, addr+"?token=x", key, "{}").Code)
	for _, test := range []struct{ method, params, contains string }{
		{"initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}`, "serverInfo"},
		{"tools/list", "{}", "request_changes"},
		{"tools/call", `{"name":"list_projects","arguments":{}}`, "demo"},
		{"tools/call", `{"name":"read_file","arguments":{"project":"demo"}}`, "error"},
	} {
		body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`, test.method, test.params)
		w := request(h, addr, key, body)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.Contains(t, strings.ToLower(w.Body.String()), strings.ToLower(test.contains))
	}
}

func TestRemotePolicy(t *testing.T) {
	secret := strings.Repeat("a", 32)
	t.Setenv("OPCODE_MCP_TOKEN", secret)
	t.Setenv("OPCODE_MCP_CLIENT_SECRET", "secret")
	c := Config{Listen: "0.0.0.0:4097"}
	deny := func() {
		t.Helper()
		_, err := c.auth(http.DefaultClient, http.NotFoundHandler())
		require.Error(t, err)
	}
	deny()
	c.OAuth = &OAuth{Resource: "https://server.example/mcp", Issuer: "https://id.example", Introspection: "https://id.example/introspect", ClientID: "id", Subject: "user"}
	deny()
	c.TLSCert, c.TLSKey = "cert", "key"
	c.OAuth.Introspection = "http://id.example/"
	deny()
	c.OAuth = nil
	c.Listen = "127.0.0.1:4097"
	t.Setenv("OPCODE_MCP_TOKEN", "short")
	deny()
}

func TestOAuth(t *testing.T) {
	const resource = "https://server.example/mcp"
	const issuer = "https://id.example"
	t.Setenv("OPCODE_MCP_CLIENT_SECRET", "secret")
	as := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, secret, ok := r.BasicAuth()
		if !ok || id != "opcode" || secret != "secret" || r.Method != "POST" {
			w.WriteHeader(401)
			return
		}
		now := time.Now().Unix()
		claims := map[string]any{"active": true, "aud": resource, "iss": issuer, "sub": "operator", "scope": "read opcode", "exp": now + 60}
		switch field := r.FormValue("token"); field {
		case "valid":
		case "array":
			claims["aud"] = []string{"other", resource}
		case "active":
			claims["active"] = false
		case "exp":
			claims["exp"] = now - 1
		case "nbf":
			claims["nbf"] = now + 60
		case "unavailable":
			w.WriteHeader(500)
			return
		case "oversize":
			_, _ = w.Write([]byte(strings.Repeat(" ", 65537)))
			return
		default:
			claims[field] = "wrong"
		}
		_ = json.NewEncoder(w).Encode(claims)
	}))
	defer as.Close()
	c := Config{Listen: ":4097", TLSCert: "cert", TLSKey: "key", OAuth: &OAuth{Resource: resource, Issuer: issuer, Introspection: as.URL, ClientID: "opcode", Subject: "operator"}}
	h, err := c.auth(as.Client(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Empty(t, r.Header.Get("Authorization"))
		w.WriteHeader(204)
	}))
	require.NoError(t, err)
	meta := "https://server.example/.well-known/oauth-protected-resource/mcp"
	w := request(h, meta, "", "")
	require.Equal(t, 200, w.Code)
	require.Contains(t, w.Body.String(), issuer)
	require.Contains(t, w.Body.String(), resource)
	for _, token := range []string{"", "iss", "sub", "scope", "aud", "exp", "nbf", "active", "unavailable", "oversize"} {
		w = request(h, resource, token, "{}")
		require.Equal(t, 401, w.Code, token)
		require.Contains(t, w.Header().Get("WWW-Authenticate"), meta)
	}
	for _, token := range []string{"valid", "array"} {
		require.Equal(t, 204, request(h, resource, token, "{}").Code)
	}
	require.Equal(t, 403, request(h, "https://wrong.example/mcp", "valid", "{}").Code)
	r := httptest.NewRequest("POST", resource, nil)
	r.Header.Set("Origin", "https://third.example")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	require.Equal(t, 403, w.Code)
}
