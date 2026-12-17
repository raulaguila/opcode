package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"net/http"
)

// Reserve before calling the agent, including across reconnects and server
// restarts. Only a definite rejection by Submit releases a reservation.
func (s *Server) reserveSubmission(w http.ResponseWriter, ctx context.Context, id, requestID, content string) bool {
	if requestID == "" {
		return true
	}
	digest := sha256.Sum256([]byte(content))
	res, err := s.db.ExecContext(ctx, `INSERT INTO server_submissions(session_id,request_id,digest)
        VALUES(?,?,?) ON CONFLICT(session_id,request_id) DO NOTHING`, id, requestID, digest[:])
	if err != nil {
		s.fail(w, 500, "cannot reserve request_id")
		return false
	}
	changed, err := res.RowsAffected()
	if err == nil && changed == 1 {
		return true
	}
	var previous []byte
	var queued sql.NullBool
	err = s.db.QueryRowContext(ctx, `SELECT digest,queued FROM server_submissions
        WHERE session_id=? AND request_id=?`, id, requestID).Scan(&previous, &queued)
	switch {
	case err != nil:
		s.fail(w, 500, "cannot read submission receipt")
	case !bytes.Equal(previous, digest[:]):
		s.fail(w, 409, "request_id already used for different content")
	case !queued.Valid:
		s.fail(w, 409, "request_id pending or outcome unknown")
	default:
		s.write(w, 202, map[string]any{"accepted": true, "queued": queued.Bool, "replayed": true})
	}
	return false
}

func (s *Server) finishSubmission(id, requestID string, queued bool, submitErr error) error {
	if requestID == "" {
		return nil
	}
	var res sql.Result
	var err error
	if submitErr != nil {
		res, err = s.db.Exec("DELETE FROM server_submissions WHERE session_id=? AND request_id=? AND queued IS NULL", id, requestID)
	} else {
		res, err = s.db.Exec("UPDATE server_submissions SET queued=? WHERE session_id=? AND request_id=? AND queued IS NULL", queued, id, requestID)
	}
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return sql.ErrNoRows
	}
	return err
}
