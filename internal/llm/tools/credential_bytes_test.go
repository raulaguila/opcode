package tools

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResponseRedaction(t *testing.T) {
	t.Setenv("OPCODE_TEST_TOKEN", "fake-secret-123")
	t.Setenv("OPCODE_TEST_SECRET", "fake-secret-123-extra")
	t.Setenv("OPCODE_TEST_PASSWORD", "fake<pass>word")
	for _, input := range []string{
		"plain reply",
		"fake-secret-123-extra fake-secret-123",
		`{"message":"fake\u003cpass\u003eword"}`,
		"Bearer abcdefghijklmnopqrstuvwxyz",
		"sk-abcdefghijklmnopqrstuvwxyz",
		"nvapi-abcdefghijklmnopqrstuvwxyz",
		"-----BEGIN PRIVATE KEY-----\nexample\n-----END PRIVATE KEY-----",
	} {
		src := []byte(input)
		result := RedactCredentialBytes(src)
		require.Equal(t, input, string(src))
		require.Equal(t, RedactCredentials(input), string(result))
		if input == "plain reply" {
			require.True(t, &src[0] == &result[0])
		} else {
			require.False(t, bytes.Equal(result, src))
			require.NotContains(t, string(result), "-extra")
		}
	}
}

func TestRedactionPreservesJSONFields(t *testing.T) {
	t.Setenv("OPCODE_TEST_PASSWORD", "fake<pass>\"word")
	data, err := MarshalRedacted([]any{"before", map[string]any{
		"message": "text \"quoted\" -----BEGIN PRIVATE KEY-----\nexample",
		"other":   "fake<pass>\"word",
		"id":      int64(9007199254740993),
	}, "after"})
	require.NoError(t, err)
	require.JSONEq(t, `["before",{"message":"text \"quoted\" [redacted]","other":"[REDACTED]","id":9007199254740993},"after"]`, string(data))
	require.Contains(t, string(data), "9007199254740993")
}

func TestRedactAfterEscapedNewline(t *testing.T) {
	data, err := MarshalRedacted("line one\nsk-abcdefghijklmnopqrstuvwxyz")
	require.NoError(t, err)
	require.JSONEq(t, `"line one\n[redacted]"`, string(data))
}
