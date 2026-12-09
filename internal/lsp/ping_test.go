package lsp

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The fallback ping opens a file while it inspects open files; holding the
// open-files lock across that call deadlocked every TypeScript server start.
func TestTypeScriptPingDoesNotDeadlockOnOpenFiles(t *testing.T) {
	root := t.TempDir()
	processTestConfig(t).WorkingDir = root
	file := filepath.Join(root, "index.ts")
	require.NoError(t, os.WriteFile(file, []byte("export {}\n"), 0600))

	client := &Client{stdin: discardWriteCloser{Writer: io.Discard}, handlers: map[int32]chan *Message{}, transportDone: make(chan struct{}), openFiles: map[string]*OpenFileInfo{"file://" + file: {}}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	done := make(chan struct{})
	go func() {
		_ = client.pingTypeScriptServer(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("pingTypeScriptServer deadlocked on openFilesMu")
	}
}
