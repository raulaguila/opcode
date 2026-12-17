package workflow

import "context"

// Owns requires a recorded project. Get alone returns a default task for
// unbound sessions, which must not grant access to legacy conversations.
func (s *Store) Owns(ctx context.Context, id string) bool {
	if s == nil || id == "" {
		return false
	}
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, ok := s.memory[id]
		return ok
	}
	var found int
	return s.db.QueryRowContext(ctx, "SELECT 1 FROM agent_workflows WHERE session_id=? AND root=?", id, s.root).Scan(&found) == nil
}

// SessionIDs loads project membership in one query for conversation lists.
func (s *Store) SessionIDs(ctx context.Context) (map[string]bool, error) {
	ids := map[string]bool{}
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		for id := range s.memory {
			ids[id] = true
		}
		return ids, nil
	}
	rows, err := s.db.QueryContext(ctx, "SELECT session_id FROM agent_workflows WHERE root=?", s.root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}
	return ids, rows.Err()
}
