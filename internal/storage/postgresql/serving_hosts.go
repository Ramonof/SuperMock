package postgresql

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"context"
)

func (s *Storage) ServingHost(ctx context.Context, id int) (string, error) {
	var host string
	err := s.db.GetContext(ctx, &host, `SELECT COALESCE((SELECT host_id FROM project_serving_hosts WHERE project_id=$1),'default')`, id)
	return host, err
}

func (s *Storage) MoveMockAPI(ctx context.Context, actor, id int, host string) error {
	if !models.ValidMockLabel(host) {
		return storage.ErrConflict
	}
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockManagedMockAPI(ctx, tx, actor, id); err != nil {
		return err
	}
	if host == "default" {
		_, err = tx.ExecContext(ctx, "DELETE FROM project_serving_hosts WHERE project_id=$1", id)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO project_serving_hosts(project_id,host_id) VALUES($1,$2)
 ON CONFLICT(project_id) DO UPDATE SET host_id=EXCLUDED.host_id`, id, host)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
