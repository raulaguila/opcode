package server

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/raulaguila/opcode/internal/llm/agent"
	"github.com/stretchr/testify/require"
)

func TestAuditInvalidResumeKeepsAttachments(t *testing.T) {
	s, _ := serverFixture(t)
	for range 64 {
		createSession(t, s)
	}
	w := api(s, "POST", "/v1/sessions", map[string]string{"resume": "missing"})
	require.Equal(t, 404, w.Code)
	require.Equal(t, 64, len(s.allowed), "attachments after a failed resume")
}

func TestAuditReplayAfterEviction(t *testing.T) {
	s, f := serverFixture(t)
	id := createSession(t, s)
	body := map[string]string{"content": "fixture", "request_id": "unique"}
	path := "/v1/sessions/" + id + "/prompt"
	require.Equal(t, 202, api(s, "POST", path, body).Code)
	f.busy.Store(false)
	f.result <- agent.AgentEvent{Outcome: "completed"}
	require.Eventually(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.outcomes[id] == "completed" }, time.Second, time.Millisecond)
	for range 63 {
		other := createSession(t, s)
		s.mu.Lock()
		s.outcomes[other] = "running"
		s.mu.Unlock()
	}
	createSession(t, s)
	require.False(t, s.allowed[id])
	require.Equal(t, 201, api(s, "POST", "/v1/sessions", map[string]string{"resume": id}).Code)
	require.Equal(t, 202, api(s, "POST", path, body).Code)
	body["content"] = "different"
	require.Equal(t, 409, api(s, "POST", path, body).Code)
	require.EqualValues(t, 1, f.requests.Load(), "submissions for the same request_id")
}

func TestAuditServerJSONRedaction(t *testing.T) {
	s, _ := serverFixture(t)
	w := httptest.NewRecorder()
	s.write(w, 200, map[string]string{"message": "Documentation: -----BEGIN PRIVATE KEY-----", "next": "other field"})
	require.True(t, json.Valid(w.Body.Bytes()), "response: %s", w.Body.String())
	require.JSONEq(t, `{"message":"Documentation: [redacted]","next":"other field"}`, w.Body.String())
}

func TestSubmissionOutcomeAcrossRestart(t *testing.T) {
	s, f := serverFixture(t)
	id := createSession(t, s)
	w := httptest.NewRecorder()
	for _, key := range []string{"pending", "accepted", "rejected"} {
		require.True(t, s.reserveSubmission(w, t.Context(), id, key, "test"))
	}
	require.NoError(t, s.finishSubmission(id, "accepted", true, nil))
	require.NoError(t, s.finishSubmission(id, "rejected", false, agent.ErrRequestCancelled))
	s.Close()
	next, err := New(t.Context(), s.app, s.db, testToken)
	require.NoError(t, err)
	defer next.Close()
	require.Equal(t, 201, api(next, "POST", "/v1/sessions", map[string]string{"resume": id}).Code)
	prompt := func(key string) *httptest.ResponseRecorder {
		return api(next, "POST", "/v1/sessions/"+id+"/prompt", map[string]string{"request_id": key, "content": "test"})
	}
	require.Equal(t, 409, prompt("pending").Code)
	require.JSONEq(t, `{"accepted":true,"queued":true,"replayed":true}`, prompt("accepted").Body.String())
	require.Zero(t, f.requests.Load())
	require.Equal(t, 202, prompt("rejected").Code)
	require.EqualValues(t, 1, f.requests.Load())
}
