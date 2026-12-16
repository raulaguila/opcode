package watcher

import (
	"github.com/raulaguila/opcode/internal/lsp/protocol"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestWatcherUnionAndBoundaries(t *testing.T) {
	a, b := protocol.WatchKind(protocol.WatchCreate), protocol.WatchKind(protocol.WatchDelete)
	for range 2 {
		w := &WorkspaceWatcher{registrations: []protocol.FileSystemWatcher{
			{GlobPattern: protocol.GlobPattern{Value: "**/*.go"}, Kind: &a},
			{GlobPattern: protocol.GlobPattern{Value: "**/*.{go,mod}"}, Kind: &b},
		}}
		ok, got := w.isPathWatched("/demo/abc.go")
		require.True(t, ok)
		require.Equal(t, a|b, got)
		a, b = b, a
	}
	require.False(t, matchesGlob("**/go.mod", "/demo/notgo.mod"))
	require.True(t, matchesGlob("**/go.mod", "/demo/go.mod"))
	relative := protocol.GlobPattern{Value: protocol.RelativePattern{BaseURI: protocol.Or_RelativePattern_baseUri{Value: "file:///demo%20dir"}, Pattern: "**/*.go"}}
	require.True(t, matchesPattern("/demo dir/a.go", relative))
	require.False(t, matchesPattern("/demo directory/a.go", relative))
}
