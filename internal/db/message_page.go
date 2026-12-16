package db

import "context"

type MessagePageParams struct {
	SessionID                    string
	BeforeCreatedAt, BeforeRowID int64
	Limit                        int
}

type MessagePageRow struct {
	Message
	RowID int64
}

// ListMessagePage reads presentation history only. Keep large binary payloads
// and opaque provider continuations in the authoritative Get/List APIs.
func (q *Queries) ListMessagePage(ctx context.Context, arg MessagePageParams) ([]MessagePageRow, error) {
	where := "session_id = ?"
	args := []any{arg.SessionID}
	if arg.BeforeRowID > 0 {
		where += " AND (created_at,rowid) < (?,?)"
		args = append(args, arg.BeforeCreatedAt, arg.BeforeRowID)
	}
	args = append(args, arg.Limit)
	// Plain text needs no JSON rewrite. Escaped keys still take the full
	// projection path, as do attachments and provider continuation records.
	query := `SELECT id,session_id,role,
CASE WHEN instr(parts,'"binary"') OR instr(parts,'"provider_state"') OR instr(parts,'\u') THEN
(SELECT json_group_array(json(CASE json_extract(value,'$.type')
WHEN 'binary' THEN json_remove(value,'$.data.Data')
WHEN 'finish' THEN json_remove(value,'$.data.provider_state')
ELSE value END)) FROM json_each(parts)) ELSE parts END,
model,created_at,updated_at,finished_at,sequence
FROM (SELECT *,rowid AS sequence FROM messages WHERE ` + where + ` ORDER BY created_at DESC,rowid DESC LIMIT ?)
ORDER BY created_at DESC,sequence DESC`
	rows, err := q.query(ctx, nil, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []MessagePageRow{}
	for rows.Next() {
		var item MessagePageRow
		if err := rows.Scan(&item.ID, &item.SessionID, &item.Role, &item.Parts, &item.Model, &item.CreatedAt, &item.UpdatedAt, &item.FinishedAt, &item.RowID); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ListMessagesFrom reads authoritative provider history. A missing or
// cross-session summary must never cause earlier messages to disappear.
func (q *Queries) ListMessagesFrom(ctx context.Context, session, summary string) ([]Message, error) {
	const query = `SELECT id,session_id,role,parts,model,created_at,updated_at,finished_at
 FROM messages WHERE session_id=? AND (created_at,rowid) >=
 (SELECT created_at,rowid FROM messages WHERE session_id=? AND id=?)
 ORDER BY created_at,rowid`
	rows, err := q.query(ctx, nil, query, session, session, summary)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Message
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.SessionID, &m.Role, &m.Parts, &m.Model, &m.CreatedAt, &m.UpdatedAt, &m.FinishedAt); err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(result) == 0 {
		return q.ListMessagesBySession(ctx, session)
	}
	return result, nil
}
