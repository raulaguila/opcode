package app

import (
	"bufio"
	"context"
	"strings"
	"testing"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/stretchr/testify/require"
)

func TestConsoleShowsEachStepOnceAndItsFailure(t *testing.T) {
	var out strings.Builder
	c := &console{session: "s", out: &out}
	shown := map[string]bool{}
	call := message.ToolCall{ID: "1", Name: "bash", Input: `{"command":"go test ./...\nmore"}`, Finished: true}
	c.show(message.Message{SessionID: "s", Parts: []message.ContentPart{call}}, shown)
	c.show(message.Message{SessionID: "s", Parts: []message.ContentPart{call}}, shown) // a later update of the same message
	c.show(message.Message{SessionID: "s", Parts: []message.ContentPart{message.ToolResult{ToolCallID: "1", Content: "FAIL x\ndetail", IsError: true}}}, shown)
	c.show(message.Message{SessionID: "other", Parts: []message.ContentPart{message.ToolCall{ID: "2", Name: "view", Finished: true}}}, shown)
	require.Equal(t, "› bash go test ./...\n  ✗ FAIL x\n", out.String())
}

func TestConsoleQuestionTakesANumberOrText(t *testing.T) {
	var out strings.Builder
	c := &console{out: &out, in: bufio.NewReader(strings.NewReader("2\n\nmeu texto\n"))}
	require.Equal(t, "postgres", c.ask("Qual banco?", []string{"sqlite", "postgres"}))
	require.Equal(t, "sqlite", c.ask("Qual banco?", []string{"sqlite", "postgres"}), "Enter takes the first")
	require.Equal(t, "meu texto", c.ask("Nome?", nil))
	require.Contains(t, out.String(), "  2. postgres")
}

func TestConsoleApprovalIsAnsweredAtTheTerminal(t *testing.T) {
	_, err := config.Load(t.TempDir(), false)
	require.NoError(t, err)
	service := permission.NewPermissionService()
	var out strings.Builder
	a := &App{Permissions: service}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	(&console{app: a, session: "s", out: &out, in: bufio.NewReader(strings.NewReader("s\nn\n"))}).run(ctx)
	ask := func() bool {
		return service.Request(ctx, permission.CreatePermissionRequest{SessionID: "s", ToolName: "bash", Description: "go test", Action: "execute", Path: "/", Params: map[string]string{"n": t.Name() + out.String()}})
	}
	require.True(t, ask(), "s grants")
	require.False(t, ask(), "n refuses")
}
