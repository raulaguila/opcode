package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnhandledPanicExitsWithFailure(t *testing.T) {
	if os.Getenv("OPCODE_TEST_FATAL_PANIC") == "1" {
		os.Exit(run(func() { panic("synthetic panic") }))
	}
	dir := t.TempDir()
	executable, err := os.Executable()
	require.NoError(t, err)
	child := exec.Command(executable, "-test.run=^TestUnhandledPanicExitsWithFailure$")
	child.Dir = dir
	child.Env = append(os.Environ(), "OPCODE_TEST_FATAL_PANIC=1")
	var exit *exec.ExitError
	require.ErrorAs(t, child.Run(), &exit)
	require.Equal(t, 1, exit.ExitCode())
	logs, err := filepath.Glob(filepath.Join(dir, "opcode-panic-main-*.log"))
	require.NoError(t, err)
	require.Len(t, logs, 1)
	data, err := os.ReadFile(logs[0])
	require.NoError(t, err)
	require.Contains(t, string(data), "synthetic panic")
	require.Equal(t, 0, run(func() {}))
}
