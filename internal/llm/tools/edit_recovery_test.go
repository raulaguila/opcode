package tools

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnmatchedEditSuggestsExactAnchorButNeverMutates(t *testing.T) {
	result := unmatchedEdit("one\n\treturn x\r\nthree", "  return x")
	require.True(t, result.IsError)
	require.Contains(t, result.Content, `"\treturn x\r"`)
	require.Contains(t, result.Content, "line 2")
	for _, raw := range []string{"return x\nreturn x", "private line", strings.Repeat("z", 2<<20) + "\nreturn x"} {
		got := unmatchedEdit(raw, "return x")
		require.True(t, got.IsError)
		require.NotContains(t, got.Content, "JSON-escaped")
	}
}

func TestInsertionHintUsesUniqueNonSensitiveSuffix(t *testing.T) {
	require.Contains(t, insertionHint("func first() {\n}\nfunc last() {\n}\n"), `"func last() {\n}"`)
	for _, text := range []string{"", "a\x00b", "\xff", "ghp_" + strings.Repeat("a", 42), strings.Repeat("x", 220)} {
		require.Empty(t, insertionHint(text))
	}
}
