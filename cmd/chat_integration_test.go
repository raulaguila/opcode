//go:build integration

package cmd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/raulaguila/opcode/internal/format"
	"github.com/stretchr/testify/require"
)

// Exercise the CLI and the actual desktop routes with isolated SQLite and a
// local Ollama fixture. Keep the desktop's first answer pending while typing.
func TestResumeAndQueueAcrossInterfaces(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	started, delivered := make(chan struct{}, 1), make(chan struct{}, 1)
	wait, release := context.WithCancel(t.Context())
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fmt.Fprintln(w, `{"data":[{"id":"fixture"}]}`)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		if bytes.Contains(body, []byte("wait here")) && wait.Err() == nil {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-wait.Done():
			case <-r.Context().Done():
				return
			}
		}
		if bytes.Contains(body, []byte("queued follow-up")) {
			select {
			case delivered <- struct{}{}:
			default:
			}
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		fmt.Fprintln(w, `{"model":"fixture","message":{"role":"assistant","content":"Hello"},"done":true,"done_reason":"stop","prompt_eval_count":10,"eval_count":2}`)
	}))
	defer provider.Close()
	defer release()
	settings := fmt.Sprintf(`{"providers":{"local":{"baseURL":"%s/v1"}},
		"models":{"local.fixture":{"provider":"local","api":"ollama","api_model":"fixture","context_window":65536,"default_max_tokens":2048}},
		"agents":{"coder":{"model":"local.fixture"}}}`, provider.URL)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".opcode"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".opcode", "config.json"), []byte(settings), 0600))
	run := func(args ...string) string {
		cmd := rootStartupCommand(t, home, append([]string{"-q", "-f", "json", "-c", project}, args...)...)
		out, err := cmd.Output()
		require.NoError(t, err, string(out))
		var result format.Result
		require.NoError(t, json.Unmarshal(out, &result))
		require.NotEmpty(t, result.SessionID)
		return result.SessionID
	}
	first := run("say hello")
	second := run("say hello again")
	require.NotEqual(t, first, second)
	require.Equal(t, first, run("continue", first, "say hello"))
	require.Equal(t, first, run("continue", "say hello again"))
	testDesktopQueue(t, home, project, started, release, delivered)
}

func testDesktopQueue(t *testing.T, home, project string, started <-chan struct{}, release context.CancelFunc, delivered <-chan struct{}) {
	t.Helper()
	cmd := rootStartupCommand(t, home, "app", "--no-open", "-c", project)
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	cmd.Stderr = os.Stderr
	require.NoError(t, cmd.Start())
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	line, err := bufio.NewReader(out).ReadString('\n')
	require.NoError(t, err)
	base, ticket, found := strings.Cut(strings.TrimSpace(strings.TrimPrefix(line, "opcode app em ")), "#t=")
	require.True(t, found)
	client := http.Client{Timeout: 10 * time.Second}
	key := ""
	post := func(path, body string, status int) map[string]any {
		req, err := http.NewRequest(http.MethodPost, base+path, bytes.NewBufferString(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		if key == "" {
			req.Header.Set("X-Opcode-Ticket", ticket)
		} else {
			req.Header.Set("X-Opcode-Key", key)
		}
		res, err := client.Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		var data map[string]any
		require.NoError(t, json.NewDecoder(res.Body).Decode(&data))
		require.Equal(t, status, res.StatusCode, data["error"])
		return data
	}
	key = post("api/key", "{}", 200)["key"].(string)
	id := post("api/sessions", `{"mode":"execute","policy":"sandboxed"}`, 201)["id"].(string)
	path := "api/sessions/" + id + "/prompt"
	require.Equal(t, false, post(path, `{"text":"wait here","mode":"execute","policy":"sandboxed"}`, 202)["queued"])
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("desktop prompt never reached the provider")
	}
	post(path, `{"text":"reject mode change","mode":"ask","policy":"sandboxed"}`, 400)
	post(path, `{"text":"reject policy change","mode":"execute","policy":"auto"}`, 400)
	require.Equal(t, true, post(path, `{"text":"queued follow-up","mode":"execute","policy":"sandboxed"}`, 202)["queued"])
	release()
	select {
	case <-delivered:
	case <-time.After(10 * time.Second):
		t.Fatal("queued prompt never reached the provider")
	}
}
