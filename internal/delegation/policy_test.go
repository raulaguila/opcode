package delegation

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/raulaguila/opcode/internal/format"
	"github.com/stretchr/testify/require"
)

func TestLimitsRoutingAndResume(t *testing.T) {
	d, r := fixture(t)
	p := d.cfg.Projects["demo"]
	p.MaxActive, p.MaxRounds, p.ComplexModel = 1, 2, "local.large"
	d.cfg.Projects["demo"] = p
	require.Empty(t, d.route(r))
	r.Plan = append(r.Plan, "two", "three", "four", "five")
	require.Equal(t, "local.large", d.route(r))
	_, err := selectModel(d.agent, "local.large")
	require.Error(t, err)
	d.agent["models"] = json.RawMessage(`{"local.large":{}}`)
	_, err = selectModel(d.agent, "local.large")
	require.NoError(t, err)
	task := Task{Status: Status{State: "interrupted", ID: uuid.NewString(), Project: r.Project, Round: 1}, Request: r}
	require.NoError(t, d.save(task))
	d.jobs[task.ID] = func() {}
	require.Error(t, d.checkLimits(task))
	delete(d.jobs, task.ID)
	require.NoError(t, d.checkout(t.Context(), task))
	require.NoError(t, os.WriteFile(filepath.Join(d.tree(task.ID), "code.txt"), []byte("reviewed\n"), 0600))
	rev, _, err := d.snapshot(t.Context(), task)
	require.NoError(t, err)
	unpublished := task
	unpublished.Revision = rev
	page, err := d.diffPage(t.Context(), unpublished, 0)
	require.NoError(t, err)
	require.Contains(t, page["text"], "+reviewed")
	require.Equal(t, rev, page["revision"])
	_, err = d.resume(t.Context(), revisionArg{task.ID, "stale"})
	require.Error(t, err)
	d.runAgent = func(context.Context, Task) (*format.Result, error) { return &format.Result{Outcome: "completed"}, nil }
	_, err = d.resume(t.Context(), revisionArg{task.ID, rev})
	require.NoError(t, err)
	result := waitTask(t, d, task.ID)
	require.Equal(t, "review", result.State)
	require.Equal(t, 2, result.Round)
	_, err = d.continueTask(task.ID, rev, "repeat", false)
	require.Error(t, err)
}

func TestPanelAndWebhook(t *testing.T) {
	d, _ := fixture(t)
	secret := strings.Repeat("x", 32)
	t.Setenv("OPCODE_ADMIN_TOKEN", secret)
	t.Setenv("OPCODE_WEBHOOK_SECRET", secret)
	d.cfg.AdminListen = "0.0.0.0:4098"
	require.Error(t, d.cfg.validateEndpoints())
	d.cfg.AdminListen = "127.0.0.1:4098"
	d.cfg.Webhook = "http://example.com"
	require.Error(t, d.cfg.validateEndpoints())
	d.cfg.Webhook = "https://example.com"
	require.NoError(t, d.cfg.validateEndpoints())
	req := httptest.NewRequest("GET", "http://127.0.0.1:4098/api/task?id=x", nil)
	check := func(want int) {
		w := httptest.NewRecorder()
		d.panel(secret).ServeHTTP(w, req)
		require.Equal(t, want, w.Code)
	}
	check(401)
	req.Header.Set("Authorization", "Bearer "+secret)
	check(400)
	req.Header.Set("Origin", "https://example.com")
	check(403)
	req.Header.Del("Origin")
	req.Host = "other"
	check(403)
	req.Host = d.cfg.AdminListen
	req.URL.Path = "/"
	check(200)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(data)
		if strings.Contains(string(data), "SECRET") || r.Header.Get("X-Opcode-Signature") != fmt.Sprintf("sha256=%x", mac.Sum(nil)) {
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	require.NoError(t, sendNotice(t.Context(), server.Client(), server.URL, secret, Status{ID: "a", Error: "SECRET"}))
}
