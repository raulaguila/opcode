package tools

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPagedViewSignsOnlyReturnedLines(t *testing.T) {
	file := filepath.Join(t.TempDir(), "source.go")
	body := strings.Repeat("line 1234567890\n", 499) + "last line"
	require.NoError(t, os.WriteFile(file, []byte(body), 0600))
	tool := NewViewTool(nil)
	offset := 0
	for pages := 0; offset < 500; pages++ {
		require.Less(t, pages, 10)
		result, err := tool.Run(WithPagedView(toolContext()), toolInput(ViewParams{FilePath: file, Offset: offset, Limit: 500}))
		require.NoError(t, err)
		require.False(t, result.IsError)
		var meta ViewResponseMetadata
		require.NoError(t, json.Unmarshal([]byte(result.Metadata), &meta))
		require.NotNil(t, meta.SourceRead)
		require.Equal(t, offset+1, meta.SourceRead.StartLine)
		require.Greater(t, meta.SourceRead.EndLine, offset)
		offset = meta.SourceRead.EndLine
		if pages == 0 {
			require.Less(t, offset, 500)
		}
		if offset < 500 {
			require.Contains(t, result.Content, "offset")
			require.NotContains(t, result.Content, "last line")
		} else {
			require.Contains(t, result.Content, "last line")
		}
	}
	require.Equal(t, 500, offset)
	result, err := tool.Run(toolContext(), toolInput(ViewParams{FilePath: file, Limit: 500}))
	require.NoError(t, err)
	require.Contains(t, result.Content, "last line")
}
