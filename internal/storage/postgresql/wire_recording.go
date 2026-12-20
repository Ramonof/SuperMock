package postgresql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

// The audit trigger records legacy and Cloud sessions in the same transaction.
// One snapshot avoids reporting a spurious transition during start or stop.
func (s *Storage) RecordingStatus(ctx context.Context, project int) (string, error) {
	var status string
	err := s.db.GetContext(ctx, &status, `SELECT CASE
 WHEN EXISTS(SELECT FROM project_proxy_recording WHERE project_id=$1) THEN 'Recording'
 WHEN EXISTS(SELECT FROM project_resource_audit_events WHERE project_id=$1
    AND resource_type='setting' AND resource_name='Proxy recording' AND action='deleted') THEN 'Stopped'
 ELSE 'NeverStarted' END`, project)
	return status, err
}

func (s *Storage) StartWireRecording(ctx context.Context, project int, target, options string) error {
	result, err := s.execAuditedChange(ctx, `INSERT INTO project_proxy_recording(project_id,target,wire_options)
 VALUES($1,$2,$3) ON CONFLICT(project_id) DO NOTHING`, project, target, options)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return storage.ErrConflict
	}
	return err
}

// Serialize each append with stop, including the size check. An upstream reply
// completing after stop must never be assigned to a later session.
func (s *Storage) StageWireCapture(ctx context.Context, project int, session int64, raw []byte, entry models.RestRequestLog, response *models.JournalResponse) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// FinishWireRecording locks the project before the session. Acquire
	// the key-share lock needed by the journal FK in that same order.
	var parent int
	err = tx.GetContext(ctx, &parent, "SELECT id FROM projects WHERE id=$1 FOR KEY SHARE", project)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.ErrConflict
	}
	if err != nil {
		return err
	}
	var id int64
	err = tx.GetContext(ctx, &id, `SELECT session_id FROM project_proxy_recording
 WHERE project_id=$1 AND session_id=$2 AND wire_options<>'' FOR UPDATE`, project, session)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.ErrConflict
	}
	if err != nil {
		return err
	}
	var fits bool
	err = tx.GetContext(ctx, &fits, `SELECT count(*)<1000 AND COALESCE(sum(octet_length(mapping)),0)+$2<=33554432
 FROM wire_recording_captures WHERE session_id=$1`, session, len(raw))
	if err != nil {
		return err
	}
	if !fits {
		return storage.ErrConflict
	}
	// Only the journal's opt-in fields are written to its row. Deleting the
	// journal entry removes it from snapshots without cancelling the recording.
	var event string
	err = tx.QueryRowContext(ctx, `INSERT INTO rest_request_logs(project_id,method,path,status,matched,request_body,request_fields,binary_body,recorded_response)
 VALUES($1,$2,$3,$4,false,$5,$6,$7,$8) RETURNING request_uuid`, project, entry.Method, entry.Path, entry.Status, entry.RequestBody, entry.RequestFields, entry.BinaryBody, response).Scan(&event)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO wire_recording_captures(session_id,mapping,request_uuid) VALUES($1,$2,$3)", session, raw, event); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Storage) FinishWireRecording(ctx context.Context, project int, session int64, persist bool, plan func([]models.RestStub, []json.RawMessage) ([]models.RestStub, error)) error {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current []models.RestStub
	if persist {
		current, err = lockWireProject(ctx, tx, project)
	} else {
		err = lockProjectForWireChange(ctx, tx, project)
	}
	if err != nil {
		return err
	}
	var id int64
	err = tx.GetContext(ctx, &id, `SELECT session_id FROM project_proxy_recording
 WHERE project_id=$1 AND session_id=$2 AND wire_options<>'' FOR UPDATE`, project, session)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.ErrConflict
	}
	if err != nil {
		return err
	}
	var group []json.RawMessage
	if err = tx.SelectContext(ctx, &group, "SELECT mapping FROM wire_recording_captures WHERE session_id=$1 ORDER BY id", session); err != nil {
		return err
	}
	changes, err := plan(current, group)
	if err != nil {
		return err
	}
	if persist {
		if err = writeRecordedChanges(ctx, tx, project, current, changes); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM project_proxy_recording WHERE session_id=$1", session); err != nil {
		return err
	}
	return wireWriteError(tx.Commit())
}

// Iterate one consistent journal snapshot. A selected request must belong to
// this project even when the caller knows a UUID from another workspace.
func (s *Storage) VisitRecordingEvents(ctx context.Context, project int, all bool, ids []string, session int64, visit func(models.WireJournalEntry, []byte) error) (string, error) {
	if session == 0 {
		return "", visitRecordingEvents(ctx, s.db, project, all, ids, 0, visit)
	}
	// Pin both reads to the same database snapshot. A concurrent stop or
	// restart must not substitute a newer session or a retained response.
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var options string
	err = tx.GetContext(ctx, &options, `SELECT wire_options FROM project_proxy_recording
 WHERE project_id=$1 AND session_id=$2 AND wire_options<>''`, project, session)
	if errors.Is(err, sql.ErrNoRows) {
		return "", storage.ErrConflict
	}
	if err != nil {
		return "", err
	}
	if err = visitRecordingEvents(ctx, tx, project, all, ids, session, visit); err != nil {
		return "", err
	}
	return options, tx.Commit()
}

func visitRecordingEvents(ctx context.Context, q sqlx.QueryerContext, project int, all bool, ids []string, session int64, visit func(models.WireJournalEntry, []byte) error) error {
	query := "SELECT " + wireColumns + `, c.mapping FROM rest_request_logs j
 LEFT JOIN (wire_recording_captures c JOIN project_proxy_recording active ON active.session_id=c.session_id)
 ON c.request_uuid=j.request_uuid AND active.project_id=j.project_id
 WHERE j.project_id=$1 AND j.grpc_code IS NULL AND j.status BETWEEN 200 AND 599`
	args := []any{project}
	if session != 0 {
		query += " AND c.session_id=$2"
		args = append(args, session)
	} else if !all {
		query += " AND (c.request_uuid IS NOT NULL OR j.recorded_response->>'proxied'='true')"
	}
	if ids != nil {
		query += " AND j.request_uuid=ANY($" + strconv.Itoa(len(args)+1) + "::uuid[])"
		args = append(args, pq.Array(ids))
	}
	rows, err := q.QueryxContext(ctx, query+" ORDER BY j.id", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var row struct {
			models.WireJournalEntry
			Mapping []byte `db:"mapping"`
		}
		if err = rows.StructScan(&row); err != nil {
			return err
		}
		if err = visit(row.WireJournalEntry, row.Mapping); err != nil {
			return err
		}
	}
	return rows.Err()
}
