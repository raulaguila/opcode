package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestPluginCheckAndCatalogRollback(t *testing.T) {
	root := t.TempDir()
	_, err := confirmCheck(&cobra.Command{}, root)
	require.Error(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "go.mod"), nil, 0600))
	cmd := &cobra.Command{}
	cmd.SetIn(strings.NewReader("no\n"))
	_, err = confirmCheck(cmd, root)
	require.Error(t, err)
	cmd.SetIn(strings.NewReader("sim\n"))
	check, err := confirmCheck(cmd, root)
	require.NoError(t, err)
	require.Equal(t, "go test ./...", check)
	old := filepath.Join(root, "catalog")
	next := filepath.Join(root, "new")
	exe, err := os.Executable()
	require.NoError(t, err)
	require.NoError(t, writeCatalog(old, exe, "/old"))
	require.NoError(t, writeCatalog(next, exe, "/new"))
	require.NoError(t, swapCatalog(old, next, old+".previous"))
	verify := func(path string) {
		var report doctorReport
		report.inspectCatalogFiles(old, path)
		require.Len(t, report.Checks, 3)
		for _, item := range report.Checks {
			require.Equal(t, "ok", item.Status)
		}
	}
	verify("/new")
	require.NoError(t, refreshCatalog(t.Context(), "rollback", old, ""))
	verify("/old")
	require.Error(t, refreshCatalog(t.Context(), "rollback", old, ""))
	verify("/old")
}
