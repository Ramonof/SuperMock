package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

// CreateMockAPI reserves the name and optional host in the transaction that
// grants the creator access. A duplicate host must not leave an orphan project.
func (s *Storage) CreateMockAPI(ctx context.Context, name, hostname string, owner int) (models.MockAPI, error) {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return models.MockAPI{}, err
	}
	defer tx.Rollback()
	id, err := insertOwnedProject(ctx, tx, name, owner)
	if err != nil {
		return models.MockAPI{}, err
	}
	api := models.MockAPI{ID: id, Name: name}
	if hostname != "" {
		err = tx.QueryRowContext(ctx, `INSERT INTO mock_hostnames(project_id,hostname)
			VALUES($1,$2) ON CONFLICT(hostname) DO NOTHING RETURNING hostname`, id, hostname).Scan(&api.Hostname)
		if errors.Is(err, sql.ErrNoRows) {
			return models.MockAPI{}, storage.ErrConflict
		}
		if err != nil {
			return models.MockAPI{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return models.MockAPI{}, err
	}
	return api, nil
}

func (s *Storage) MockAPI(ctx context.Context, id int) (models.MockAPI, error) {
	var api models.MockAPI
	err := s.db.QueryRowContext(ctx, `SELECT p.id,p.name,COALESCE(h.hostname,'')
		FROM projects p LEFT JOIN mock_hostnames h ON p.id=h.project_id WHERE p.id=$1`, id).
		Scan(&api.ID, &api.Name, &api.Hostname)
	return api, err
}

func (s *Storage) MockProjectID(ctx context.Context, hostname string) (int, error) {
	var id int
	err := s.db.GetContext(ctx, &id, "SELECT project_id FROM mock_hostnames WHERE hostname=$1", hostname)
	return id, err
}
