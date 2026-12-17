-- +goose Up
CREATE TABLE server_submissions (
    ordinal INTEGER PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    request_id TEXT NOT NULL,
    digest BLOB NOT NULL,
    queued INTEGER CHECK(queued IN (0, 1)),
    UNIQUE(session_id, request_id)
);
CREATE INDEX server_submissions_recent ON server_submissions(session_id, ordinal DESC);

-- NULL means an interrupted submission whose outcome is unknown. Never
-- discard such a reservation and silently repeat a possible side effect.
-- +goose StatementBegin
CREATE TRIGGER trim_server_submissions AFTER UPDATE OF queued ON server_submissions
BEGIN
    DELETE FROM server_submissions WHERE ordinal IN (
        SELECT ordinal FROM server_submissions
        WHERE session_id = NEW.session_id AND queued IS NOT NULL
        ORDER BY ordinal DESC LIMIT -1 OFFSET 128
    );
END;
-- +goose StatementEnd

-- +goose Down
DROP TABLE server_submissions;
