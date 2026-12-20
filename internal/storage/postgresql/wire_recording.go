package postgresql

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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
func (s *Storage) StageWireCapture(ctx context.Context, project int, session int64, raw []byte) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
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
	if _, err = tx.ExecContext(ctx, "INSERT INTO wire_recording_captures(session_id,mapping) VALUES($1,$2)", session, raw); err != nil {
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
