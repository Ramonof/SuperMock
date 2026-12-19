package postgresql

import (
	"context"

	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
)

func (s *Storage) DeleteRegularUser(ctx context.Context, id int) error {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var role string
	if err := tx.GetContext(ctx, &role, `SELECT role FROM users WHERE id=$1 FOR UPDATE`, id); err != nil {
		return err
	}
	if role != "user" {
		return storage.ErrConflict
	}

	if err := deleteWorkspaceLogin(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

func deleteWorkspaceLogin(ctx context.Context, tx *sqlx.Tx, id int) error {
	// The original role_models FK predates cascading deletes. Team membership
	// and personal source and key grants already cascade from users.
	if _, err := tx.ExecContext(ctx, `DELETE FROM role_models WHERE user_id=$1`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id=$1`, id); err != nil {
		return err
	}
	return nil
}
