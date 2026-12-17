package tools

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSavepointRestoreBatch(t *testing.T) {
	dir := t.TempDir()
	a, b, c := filepath.Join(dir, "a"), filepath.Join(dir, "b"), filepath.Join(dir, "c")
	one, two, three := "one", "two", "three"
	require.NoError(t, os.WriteFile(a, []byte(one), 0600))
	require.NoError(t, os.WriteFile(b, []byte(two), 0750))
	var point Savepoint
	ctx := WithSavepoint(t.Context(), &point)
	require.NoError(t, ApplyFileChanges(ctx, []FileChange{{a, &one, &two}, {b, &two, nil}, {c, nil, &one}}))
	require.NoError(t, ApplyFileChanges(ctx, []FileChange{{a, &two, &three}, {b, nil, &three}}))
	require.Equal(t, []string{a, b, c}, point.Paths())
	three = "changed by caller"
	require.NoError(t, point.Restore(ctx))
	require.False(t, point.Pending())
	require.NoError(t, point.Restore(ctx))
	for file, want := range map[string]string{a: one, b: two} {
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		require.Equal(t, want, string(data))
	}
	info, err := os.Stat(b)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0750), info.Mode().Perm())
	require.NoFileExists(t, c)
}

func TestSavepointRefusesConflictWithoutPartialRestore(t *testing.T) {
	for _, kind := range []string{"contents", "link", "permissions", "between edits", "observer"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
			var point Savepoint
			ctx := WithSavepoint(t.Context(), &point)
			one, two, three := "one", "two", "three"
			require.NoError(t, ApplyFileChanges(ctx, []FileChange{{a, nil, &one}, {b, nil, &two}}))
			switch kind {
			case "contents":
				require.NoError(t, os.WriteFile(b, []byte(three), 0600))
			case "link":
				require.NoError(t, os.Remove(b))
				require.NoError(t, os.Symlink(a, b))
			case "permissions":
				require.NoError(t, os.Chmod(b, 0600))
			case "between edits":
				require.NoError(t, os.WriteFile(b, []byte(three), 0600))
				require.NoError(t, ApplyFileChanges(ctx, []FileChange{{b, &three, &one}}))
			case "observer":
				ctx = WithChangeObserver(ctx, func([]FileChange) error { return errors.New("record failed") })
			}
			require.Error(t, point.Restore(ctx))
			data, err := os.ReadFile(a)
			require.NoError(t, err)
			require.Equal(t, one, string(data))
			data, err = os.ReadFile(b)
			require.NoError(t, err)
			require.Equal(t, map[string]string{"contents": three, "link": one, "permissions": two, "between edits": one, "observer": two}[kind], string(data))
		})
	}
}

func TestSavepointVerifyAcrossEdits(t *testing.T) {
	dir := t.TempDir()
	first, next := "a", "b"
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	var point Savepoint
	ctx := WithSavepoint(t.Context(), &point)
	require.NoError(t, ApplyFileChanges(ctx, []FileChange{{Path: a, After: &first}}))
	require.NoError(t, point.Verify(ctx))
	require.NoError(t, os.WriteFile(a, []byte("external"), 0600))
	require.NoError(t, ApplyFileChanges(ctx, []FileChange{{Path: b, After: &next}}))
	require.Error(t, point.Verify(ctx))
	require.Error(t, point.Restore(ctx))
	data, err := os.ReadFile(a)
	require.NoError(t, err)
	require.Equal(t, "external", string(data))
}
