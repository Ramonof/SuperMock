package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

const auditDestinationColumns = `id,bucket,role_arn,created_at,last_success,last_error,test_requested_at,test_completed_at,test_error`

func (s *Storage) WorkspaceAuditDestination(ctx context.Context) (models.AuditDestination, error) {
	var result models.AuditDestination
	err := s.db.GetContext(ctx, &result, `SELECT `+auditDestinationColumns+` FROM audit_destinations WHERE project_id IS NULL`)
	return result, err
}

func (s *Storage) CreateAuditDestination(ctx context.Context, target models.AuditTarget) (models.AuditDestination, error) {
	var result models.AuditDestination
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	err = tx.GetContext(ctx, &result, `INSERT INTO audit_destinations(bucket,role_arn) VALUES($1,$2)
   ON CONFLICT DO NOTHING RETURNING `+auditDestinationColumns, target.Bucket, target.RoleARN)
	if errors.Is(err, sql.ErrNoRows) {
		return result, storage.ErrConflict
	}
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func (s *Storage) RequestAuditTest(ctx context.Context, id int64) error {
	// Repeated clicks while the same request is pending are idempotent.
	var found int64
	return s.db.QueryRowContext(ctx, `UPDATE audit_destinations SET
  test_requested_at=CASE WHEN test_completed_at IS NULL AND test_requested_at IS NOT NULL THEN test_requested_at ELSE clock_timestamp() END,
  test_completed_at=NULL,test_error=NULL WHERE project_id IS NULL AND id=$1 RETURNING id`, id).Scan(&found)
}

func (s *Storage) DeleteAuditDestination(ctx context.Context, id int64) error {
	result, err := s.execAuditedChange(ctx, `DELETE FROM audit_destinations WHERE project_id IS NULL AND id=$1`, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return sql.ErrNoRows
	}
	return err
}
