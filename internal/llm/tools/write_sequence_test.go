package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/raulaguila/opcode/internal/permission"
	"github.com/stretchr/testify/require"
)

func TestWriteNumberedLines(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`{"file_path":"template","content":"{n}"}`, "{n}"},
		{`{"file_path":"table","content":"id,name\r\n{n},row{n}\r\nend\r\n","sequence_start":-1,"sequence_end":1}`, "id,name\r\n-1,row-1\r\n0,row0\r\n1,row1\r\nend\r\n"},
		{`{"file_path":"ids","content":"{n}","sequence_start":2147483646,"sequence_end":2147483647}`, "2147483646\n2147483647"},
		{`{"file_path":"ids","content":"{n}\n","sequence_start":0,"sequence_end":0}`, "0\n"},
	} {
		params, invalid := parseWriteParams(tc.raw)
		require.Nil(t, invalid)
		require.Equal(t, tc.want, params.Content)
	}
}

func TestWriteRejectsInvalidSequences(t *testing.T) {
	for _, fields := range []string{
		`"sequence_start":1`, `"sequence_end":1`, `"sequence_start":null,"sequence_end":null`,
		`"sequence_start":2,"sequence_end":1`, `"sequence_start":0,"sequence_end":10000`,
		`"sequence_start":1.5,"sequence_end":3`, `"sequence_start":0,"sequence_end":2147483648`,
		`"sequence_start":-2147483648,"sequence_end":2147483647`,
	} {
		_, invalid := parseWriteParams(`{"file_path":"ids","content":"{n}",` + fields + "}")
		require.NotNil(t, invalid, fields)
	}
	for _, content := range []string{"missing marker", "a{n}\nb{n}", strings.Repeat("a", 120) + "{n}"} {
		_, err := numberedLines(content, json.RawMessage("1"), json.RawMessage("10000"))
		require.Error(t, err)
	}
	t.Setenv("OPCODE_TEST_SECRET", "credential-42")
	_, err := numberedLines("credential-{n}", json.RawMessage("40"), json.RawMessage("45"))
	require.ErrorContains(t, err, "credential")
}

func TestWriteSequenceUsesNativeDiffAndReadGuard(t *testing.T) {
	root, permissions := nativePolicyFixture(t)
	path := filepath.Join(root, "rows.csv")
	tool := SecureTool(NewWriteTool(nil, permissions), permissions)
	params := map[string]any{"file_path": path, "content": "id\n{n}\n", "sequence_start": 5, "sequence_end": 7}
	response, err := runPolicyTool(t, tool, params)
	require.NoError(t, err)
	require.False(t, response.IsError, response.Content)
	var result WriteResponseMetadata
	require.NoError(t, json.Unmarshal([]byte(response.Metadata), &result))
	require.Contains(t, result.Diff, "+5\n+6\n+7")
	require.NotContains(t, result.Diff, "{n}")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "id\n5\n6\n7\n", string(data))

	other := filepath.Join(root, "unread.csv")
	require.NoError(t, os.WriteFile(other, []byte("original"), 0600))
	params["file_path"] = other
	response, err = runPolicyTool(t, tool, params)
	require.NoError(t, err)
	require.True(t, response.IsError)
	data, err = os.ReadFile(other)
	require.NoError(t, err)
	require.Equal(t, "original", string(data))
}

func TestWriteSequenceShowsExpandedDiffBeforeApproval(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rows.txt")
	permissions := &denyingPermissions{}
	_, err := runPolicyTool(t, NewWriteTool(nil, permissions), map[string]any{
		"file_path": path, "content": "row {n}", "sequence_start": 3, "sequence_end": 4,
	})
	require.ErrorIs(t, err, permission.ErrorPermissionDenied)
	require.Len(t, permissions.requests, 1)
	diff := permissions.requests[0].Params.(WritePermissionsParams).Diff
	require.Contains(t, diff, "+row 3\n+row 4")
	require.NotContains(t, diff, "{n}")
	require.NoFileExists(t, path)
}
