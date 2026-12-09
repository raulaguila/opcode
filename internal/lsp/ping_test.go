package lsp

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
)

// The fallback ping opens a file while it inspects open files; holding the
// open-files lock across that call deadlocked every TypeScript server start.
func TestTypeScriptPingDoesNotDeadlockOnOpenFiles(t *testing.T) {
	root := t.TempDir()
	settings := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(settings, []byte(`{}`), 0600))
	viper.SetConfigFile(settings)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if config.Get() == nil {
		_, err := config.Load(root, false)
		require.NoError(t, err)
	}
	previous := config.Get().WorkingDir
	config.Get().WorkingDir = root
	t.Cleanup(func() { config.Get().WorkingDir = previous })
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
