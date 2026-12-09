package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/raulaguila/opcode/internal/lsp/protocol"
	"github.com/stretchr/testify/require"
)

// A session reads hundreds of files; the server must not keep them all open.
func TestOpenFilesStayBoundedClosingTheLeastRecentlyUsed(t *testing.T) {
	root := t.TempDir()
	processTestConfig(t).WorkingDir = root
	client := &Client{stdin: discardWriteCloser{Writer: io.Discard}, openFiles: map[string]*OpenFileInfo{}}
	ctx := context.Background()
	paths := make([]string, MaxOpenFiles+5)
	for i := range paths {
		paths[i] = filepath.Join(root, fmt.Sprintf("f%d.go", i))
		require.NoError(t, os.WriteFile(paths[i], []byte("package x\n"), 0600))
	}
	for i, path := range paths {
		require.NoError(t, client.OpenFile(ctx, path))
		if i > 0 {
			require.NoError(t, client.OpenFile(ctx, paths[0])) // keeps the first one in use
		}
	}
	require.Len(t, client.openFiles, MaxOpenFiles)
	require.True(t, client.IsFileOpen(paths[0]))
	require.False(t, client.IsFileOpen(paths[1]))
	require.True(t, client.IsFileOpen(paths[len(paths)-1]))
}

func TestPublishedDiagnosticsMoveTheVersionAndReadsAreCopies(t *testing.T) {
	client := &Client{diagnostics: map[protocol.DocumentUri][]protocol.Diagnostic{}}
	before := client.DiagnosticsVersion()
	params, _ := json.Marshal(map[string]any{"uri": "file:///a.go", "diagnostics": []any{}})
	HandleDiagnostics(client, params)
	require.Equal(t, before+1, client.DiagnosticsVersion())
	snapshot := client.GetDiagnostics()
	delete(snapshot, "file:///a.go")
	require.Len(t, client.GetDiagnostics(), 1)
}
