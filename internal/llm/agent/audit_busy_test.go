package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/memoryindex"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/workflow"
	"github.com/stretchr/testify/require"
)

type gatedMessages struct {
	*memoryMessages
	entered, release chan struct{}
}

func (g *gatedMessages) List(ctx context.Context, owner string) ([]message.Message, error) {
	select {
	case g.entered <- struct{}{}:
	default: // only the first list is held
	}
	<-g.release
	return g.memoryMessages.List(ctx, owner)
}

func TestAuditClaimsTheSessionBeforeScanning(t *testing.T) {
	a, _, m, root := runtimeAgent(t, workflow.Execute)
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0600))
	gate := &gatedMessages{memoryMessages: m, entered: make(chan struct{}, 1), release: make(chan struct{})}
	a.messages = gate
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		if events, err := a.Audit(ctx, "s"); err == nil {
			for range events {
			}
		}
	}()
	select {
	case <-gate.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("audit did not start")
	}
	require.True(t, a.IsSessionBusy("s"), "the session is busy while the audit prepares")
	_, err := a.Audit(ctx, "s")
	require.ErrorIs(t, err, ErrSessionBusy, "a second audit cannot start alongside the first")
	a.Cancel("s")
	close(gate.release)
	<-done
}

type lookupMessages struct{ *memoryMessages }

func (l lookupMessages) Get(_ context.Context, id string) (message.Message, error) {
	items, _ := l.List(context.Background(), "s")
	for _, msg := range items {
		if msg.ID == id {
			return msg, nil
		}
	}
	return message.Message{}, errors.New("message not found")
}

func TestSearchFallsBackWhenIndexHoldsOnlyDeletedMessages(t *testing.T) {
	a, _, m, _ := runtimeAgent(t, workflow.Execute)
	cfg := config.Get()
	data := cfg.Data.Directory
	cfg.Data.Directory = t.TempDir()
	t.Cleanup(func() { cfg.Data.Directory = data })
	a.messages = lookupMessages{m}
	ctx := context.Background()
	require.NoError(t, memoryindex.Upsert(ctx, cfg.Data.Directory, config.WorkingDirectory(), memoryindex.Document{ID: "message:deleted", Kind: "conversation", Session: "s", Text: "rotate the auth secret", Stamp: 1}))
	_, err := m.Create(ctx, "s", message.CreateMessageParams{Role: message.User, Parts: []message.ContentPart{message.TextContent{Text: "the auth middleware lives in server.go"}}})
	require.NoError(t, err)
	result, err := a.contextSearchConversation("s", ctx, tools.ToolCall{Input: `{"query":"auth"}`})
	require.NoError(t, err)
	encoded, _ := json.Marshal(result)
	require.Contains(t, string(encoded), "auth middleware", "a live match is found even when the index only holds deleted ones")
}
