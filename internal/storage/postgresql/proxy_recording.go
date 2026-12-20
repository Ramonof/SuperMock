package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func (s *Storage) ProxyRecording(ctx context.Context, project int) (models.ProxyRecording, error) {
	var session models.ProxyRecording
	err := s.db.GetContext(ctx, &session, "SELECT session_id,target,duplicate_policy,transformation_rules,wire_options FROM project_proxy_recording WHERE project_id=$1", project)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return session, err
}

func (s *Storage) StartProxyRecording(ctx context.Context, project int, target, policy, rules string) (models.ProxyRecording, error) {
	var session models.ProxyRecording
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return session, err
	}
	defer tx.Rollback()
	err = tx.GetContext(ctx, &session, `INSERT INTO project_proxy_recording(project_id,target,duplicate_policy,transformation_rules) VALUES($1,$2,$3,$4)
		ON CONFLICT(project_id) DO NOTHING RETURNING session_id,target,duplicate_policy,transformation_rules`, project, target, policy, rules)
	if errors.Is(err, sql.ErrNoRows) {
		err = storage.ErrConflict
	}
	if err != nil {
		return session, err
	}
	return session, tx.Commit()
}

func (s *Storage) StopProxyRecording(ctx context.Context, project int, id int64) error {
	result, err := s.execAuditedChange(ctx, "DELETE FROM project_proxy_recording WHERE project_id=$1 AND session_id=$2", project, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return storage.ErrConflict
	}
	return err
}
