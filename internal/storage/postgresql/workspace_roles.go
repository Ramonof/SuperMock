package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
)

// Serialize changes to the administrator set on the singleton workspace row.
// Recheck the actor after acquiring it: a concurrent request may have removed
// their privileges while this request was waiting.
func lockWorkspaceMember(ctx context.Context, tx *sqlx.Tx, actor, target int) (string, error) {
	var id string
	if err := tx.GetContext(ctx, &id, `SELECT instance_id::text FROM audit_export_identity FOR UPDATE`); err != nil {
		return "", err
	}
	var current string
	err := tx.GetContext(ctx, &current, `SELECT role FROM users WHERE id=$1 FOR UPDATE`, actor)
	if errors.Is(err, sql.ErrNoRows) || err == nil && current != "admin" {
		return "", storage.ErrNotWorkspaceAdmin
	}
	if err != nil {
		return "", err
	}
	var role string
	if err := tx.GetContext(ctx, &role, `SELECT role FROM users WHERE id=$1 FOR UPDATE`, target); err != nil {
		return "", err
	}
	return role, nil
}

func requireAnotherAdmin(ctx context.Context, tx *sqlx.Tx, target int) error {
	var other bool
	if err := tx.GetContext(ctx, &other, `SELECT EXISTS(SELECT 1 FROM users WHERE role='admin' AND id<>$1)`, target); err != nil {
		return err
	}
	if !other {
		return storage.ErrLastWorkspaceAdmin
	}
	return nil
}

func (s *Storage) SetWorkspaceRole(ctx context.Context, actor, target int, role string) error {
	if role != "admin" && role != "user" {
		return errors.New("invalid workspace role")
	}
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	previous, err := lockWorkspaceMember(ctx, tx, actor, target)
	if err != nil {
		return err
	}
	if previous == role {
		return nil
	}
	if role == "user" {
		if err := requireAnotherAdmin(ctx, tx, target); err != nil {
			return err
		}
		// Invitations are delegated authority. Re-promotion must not revive them.
		if _, err = tx.ExecContext(ctx, `DELETE FROM workspace_invitations WHERE sender_id=$1`, target); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE users SET role=$2 WHERE id=$1`, target, role); err != nil {
		return err
	}
	return tx.Commit()
}
