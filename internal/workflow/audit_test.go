package workflow

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/raulaguila/opcode/internal/db"
	"github.com/stretchr/testify/require"
)

func TestAuditTwoStores(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "workflow.db")
	root := t.TempDir()
	conn, err := sql.Open("sqlite3", path)
	require.NoError(t, err)
	defer conn.Close()
	goose.SetBaseFS(db.FS)
	require.NoError(t, goose.SetDialect("sqlite3"))
	require.NoError(t, goose.Up(conn, "migrations"))
	_, err = conn.Exec("INSERT INTO sessions(id,title,created_at,updated_at) VALUES('same','demo',0,0)")
	require.NoError(t, err)
	other, err := sql.Open("sqlite3", path)
	require.NoError(t, err)
	defer other.Close()
	a, b := New(conn, root, Execute), New(other, root, Execute)
	_, err = a.update(ctx, "same", func(task *Task) error {
		_, err := b.SetMode(ctx, "same", Plan)
		return err
	})
	require.ErrorIs(t, err, ErrConflict, "concurrent insert")
	_, err = a.SetMode(ctx, "same", Execute)
	require.NoError(t, err)
	// Interleave two updates deterministically after the first read.
	_, err = a.update(ctx, "same", func(task *Task) error {
		if _, err := b.SetMode(ctx, "same", Plan); err != nil {
			return err
		}
		task.WorkspaceRequired = true
		return nil
	})
	require.ErrorIs(t, err, ErrConflict)
	saved, err := b.Get(ctx, "same")
	require.NoError(t, err)
	require.Equal(t, Plan, saved.Mode, "another writer must not undo the saved mode")
}
