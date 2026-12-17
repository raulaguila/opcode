package tools

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
)

// Savepoint is local to a single, serial tool batch. It retains only files
// actually committed by the file tools, never a checkout or arbitrary paths.
type Savepoint struct {
	inverse  map[string]fileChange
	conflict bool
}

type savepointKey struct{}

func WithSavepoint(ctx context.Context, s *Savepoint) context.Context {
	return context.WithValue(ctx, savepointKey{}, s)
}

func (s *Savepoint) Pending() bool { return len(s.inverse) > 0 }

func (s *Savepoint) Paths() []string { return slices.Sorted(maps.Keys(s.inverse)) }

func snapshotText(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func (s *Savepoint) capture(stages []*stagedFile, paths []string, changes map[string]fileChange) {
	if s.inverse == nil {
		s.inverse = make(map[string]fileChange)
	}
	for i, path := range paths {
		c := changes[path]
		undo, ok := s.inverse[path]
		if !ok {
			mode := stages[i].originalMode
			undo = fileChange{next: snapshotText(c.old), restoreMode: &mode}
		} else if !sameContents(undo.old, c.old) || undo.expectedMode != stages[i].originalMode {
			// Never merge edits separated by an external write.
			s.conflict = true
		}
		undo.old = snapshotText(c.next)
		undo.expectedMode = stages[i].originalMode
		if c.next == nil {
			undo.expectedMode = 0644
		}
		s.inverse[path] = undo
	}
}

func sameContents(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }

// Restore uses the ordinary transaction, so a mismatch on any file aborts
// the whole operation. Keep the original write scope and mutation observers.
func (s *Savepoint) Restore(ctx context.Context) error {
	if s.conflict {
		return fmt.Errorf("cannot restore edits across an external change")
	}
	inverse := make(map[string]fileChange)
	for path, c := range s.inverse {
		if sameContents(c.old, c.next) && (c.next == nil || c.expectedMode == *c.restoreMode) {
			continue
		}
		inverse[path] = c
	}
	if len(inverse) > 0 {
		if err := applyFiles(WithSavepoint(ctx, nil), inverse); err != nil {
			return err
		}
		lastReadMutex.Lock()
		for path := range inverse {
			delete(lastReads, path)
		}
		lastReadMutex.Unlock()
	}
	*s = Savepoint{}
	return nil
}

// Verify checks all files in a pending group, including those untouched by
// the latest edit. A successful command alone cannot validate external writes.
func (s *Savepoint) Verify(ctx context.Context) error {
	if s.conflict {
		return fmt.Errorf("external change between edits")
	}
	for path, c := range s.inverse {
		if err := ctx.Err(); err != nil {
			return err
		}
		expected := ""
		if c.old != nil {
			expected = fmt.Sprintf("%x", sha256.Sum256([]byte(*c.old)))
		}
		if err := VerifyFileFingerprint(ctx, path, expected); err != nil {
			return err
		}
		if c.old == nil {
			continue
		}
		info, err := statFile(ctx, path)
		if err != nil {
			return err
		}
		if info.Mode().Perm() != c.expectedMode {
			return fmt.Errorf("permissions changed since edit")
		}
	}
	return nil
}
