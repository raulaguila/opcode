package tools

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPortIsTheLastAddressAProcessAnnounced(t *testing.T) {
	require.Equal(t, "5173", ProcessSnapshot{Stdout: "starting on http://localhost:3000\n\x1b[32mready\x1b[0m http://127.0.0.1:5173/"}.Port())
	require.Empty(t, ProcessSnapshot{Stdout: "no address here: 12"}.Port())
}
