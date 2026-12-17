//go:build linux && opcode_mcp_container

package shell

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Run by make test-mcp-image using the same user and security settings as MCP.
// A missing sandbox must fail this test, never skip it.
func TestMCPImageIsolation(t *testing.T) {
	require.NotZero(t, os.Geteuid())
	status, err := os.ReadFile("/proc/self/status")
	require.NoError(t, err)
	for _, field := range []string{"CapEff:\t0000000000000000", "CapBnd:\t0000000000000000", "NoNewPrivs:\t1", "Seccomp:\t2"} {
		require.Contains(t, string(status), field)
	}
	require.NoError(t, RecheckSandbox())
	work := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(work, ".env"), []byte("fixture"), 0600))
	require.FileExists(t, "/etc/passwd")
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	cmd, err := Command(WithDelegatedLimits(t.Context()), work, fmt.Sprintf(`
        set -eu
        test ! -s .env
        test ! -e /etc/passwd
        test ! -e /proc/1
        test ! -w /usr/bin
        if (echo unexpected >/dev/tcp/127.0.0.1/%d) 2>/dev/null; then exit 1; fi
        echo ok > result
    `, port))
	require.NoError(t, err)
	require.Equal(t, "bwrap", filepath.Base(cmd.Path))
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	result, err := os.ReadFile(filepath.Join(work, "result"))
	require.NoError(t, err)
	require.Equal(t, "ok\n", string(result))
}
