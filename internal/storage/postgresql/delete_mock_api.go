package postgresql

import (
	"context"
	"database/sql"

	"SuperStub/internal/storage"
)

// DeleteMockAPI checks effective access and removes legacy dependencies and
// the project in the same snapshot. Concurrent changes can abort the entire
// transaction, but never leave a partially deleted project.
func (s *Storage) DeleteMockAPI(ctx context.Context, actor, project int) error {
	tx, err := s.beginAuditedChange(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var permitted bool
	if err = tx.GetContext(ctx, &permitted, `SELECT EXISTS (
        SELECT 1 FROM users WHERE id=$1 AND role='admin'
        UNION ALL SELECT 1 FROM effective_project_roles WHERE project_id=$2 AND user_id=$1 AND role='admin'
    )`, actor, project); err != nil {
		return err
	}
	if !permitted {
		return storage.ErrNotProjectAdmin
	}
	var locked int
	if err = tx.GetContext(ctx, &locked, "SELECT id FROM projects WHERE id=$1 FOR UPDATE", project); err != nil {
		return err
	}
	// The four original references predate ON DELETE CASCADE. Removing their
	// rows while the parent still exists also keeps names in the audit trail.
	for _, stmt := range []string{
		"DELETE FROM reststubs WHERE project_id=$1",
		"DELETE FROM grpc_stubs WHERE project_id=$1",
		"DELETE FROM grpc_protos WHERE project_id=$1",
		"DELETE FROM role_models WHERE project_id=$1",
		"DELETE FROM projects WHERE id=$1",
	} {
		if _, err = tx.ExecContext(ctx, stmt, project); err != nil {
			return err
		}
	}
	return tx.Commit()
}
