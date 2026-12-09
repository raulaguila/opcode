package tools

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPinnedDirectoryIgnoresLaterSymlinkSwap(t *testing.T) {
	base, outside := t.TempDir(), t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(base, "conf"), 0755))
	root, err := os.OpenRoot(base)
	require.NoError(t, err)
	defer root.Close()

	require.NoError(t, os.Symlink(outside, filepath.Join(base, "link")))
	_, err = pinDirectory(root, "link")
	require.Error(t, err, "a symlinked component is refused")

	pinned, err := pinDirectory(root, "conf")
	require.NoError(t, err)
	defer pinned.Close()
	require.NoError(t, os.Rename(filepath.Join(base, "conf"), filepath.Join(base, "real")))
	require.NoError(t, os.Symlink(outside, filepath.Join(base, "conf")))
	require.NoError(t, pinned.WriteFile("config", []byte("x"), 0600))
	require.FileExists(t, filepath.Join(base, "real", "config"), "the write stays in the directory that was checked")
	require.NoFileExists(t, filepath.Join(outside, "config"))

	created, err := pinDirectory(root, "new/deep")
	require.NoError(t, err)
	created.Close()
	require.DirExists(t, filepath.Join(base, "new", "deep"))
}
