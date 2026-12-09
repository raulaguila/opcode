-- name: CreateSession :one
INSERT INTO sessions (
    id,
    parent_session_id,
    title,
    message_count,
    prompt_tokens,
    completion_tokens,
    cost,
    summary_message_id,
    updated_at,
    created_at
) VALUES (
    ?,
    ?,
    ?,
    ?,
    ?,
    ?,
    ?,
    null,
    strftime('%s', 'now'),
    strftime('%s', 'now')
) RETURNING *;

-- name: GetSessionByID :one
SELECT *
FROM sessions
WHERE id = ? LIMIT 1;

-- name: ListSessions :many
SELECT *
FROM sessions
WHERE parent_session_id is NULL
ORDER BY created_at DESC;

-- Each writer changes only its own columns, so a slow title or summary reply
-- cannot overwrite usage recorded meanwhile from a stale copy of the row.

-- name: RenameSession :one
UPDATE sessions
SET title = ?
WHERE id = ?
RETURNING *;

-- name: AddSessionUsage :one
UPDATE sessions
SET
    cost = cost + sqlc.arg(cost),
    prompt_tokens = sqlc.arg(prompt_tokens),
    completion_tokens = sqlc.arg(completion_tokens)
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: SetSessionSummary :one
UPDATE sessions
SET summary_message_id = ?
WHERE id = ?
RETURNING *;


-- name: DeleteSession :exec
DELETE FROM sessions
WHERE id = ?;
