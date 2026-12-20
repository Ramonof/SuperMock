package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

// CreateMockAPI reserves the name and optional host in the transaction that
// grants the creator access. A duplicate host must not leave an orphan project.
func (s *Storage) CreateMockAPI(ctx context.Context, input models.MockAPI, owner int) (models.MockAPI, error) {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return models.MockAPI{}, err
	}
	defer tx.Rollback()
	id, err := insertOwnedProject(ctx, tx, input.Name, owner)
	if err != nil {
		return models.MockAPI{}, err
	}
	if err = reserveMockHost(ctx, tx, id, input.Hostname); err != nil {
		return models.MockAPI{}, err
	}
	if input.Description != "" {
		if err = writeMockDescription(ctx, tx, id, input.Description); err != nil {
			return models.MockAPI{}, err
		}
	}
	api, err := readMockAPI(ctx, tx, id)
	if err != nil {
		return models.MockAPI{}, err
	}
	if err = tx.Commit(); err != nil {
		return models.MockAPI{}, err
	}
	return api, nil
}

func reserveMockHost(ctx context.Context, tx *sqlx.Tx, id int, hostname string) error {
	if hostname == "" {
		return nil
	}
	var reserved string
	err := tx.QueryRowContext(ctx, `INSERT INTO mock_hostnames(project_id,hostname)
        VALUES($1,$2) ON CONFLICT(hostname) DO NOTHING RETURNING hostname`, id, hostname).Scan(&reserved)
	var pg *pq.Error
	if errors.Is(err, sql.ErrNoRows) || (errors.As(err, &pg) && pg.Constraint == "workspace_project_routes_hostname_key") {
		return storage.ErrConflict
	}
	return err
}

func (s *Storage) MockAPI(ctx context.Context, id int) (models.MockAPI, error) {
	return readMockAPI(ctx, s.db, id)
}

func readMockAPI(ctx context.Context, db sqlx.QueryerContext, id int) (models.MockAPI, error) {
	var api models.MockAPI
	err := db.QueryRowxContext(ctx, `SELECT p.id,p.name,COALESCE(h.hostname,''),p.created_at,COALESCE(d.description,'')
  FROM projects p LEFT JOIN mock_hostnames h ON p.id=h.project_id
  LEFT JOIN mock_api_descriptions d ON d.project_id=p.id WHERE p.id=$1`, id).
		Scan(&api.ID, &api.Name, &api.Hostname, &api.CreatedDate, &api.Description)
	api.CreatedDate = api.CreatedDate.UTC()
	return api, err
}

func (s *Storage) MockProjectID(ctx context.Context, hostname string) (int, error) {
	var id int
	query := "SELECT project_id FROM mock_hostnames WHERE hostname=$1"
	if s.directory != nil {
		query = "SELECT project_id FROM workspace_project_routes WHERE hostname=$1"
	}
	err := s.db.GetContext(ctx, &id, query, hostname)
	return id, err
}

func lockManagedMockAPI(ctx context.Context, tx *sqlx.Tx, actor, project int) error {
	var err error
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
	return nil
}

func (s *Storage) UpdateMockAPI(ctx context.Context, actor, id int, patch models.MockAPIUpdate) (models.MockAPI, error) {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return models.MockAPI{}, err
	}
	defer tx.Rollback()
	if err = lockManagedMockAPI(ctx, tx, actor, id); err != nil {
		return models.MockAPI{}, err
	}
	if patch.Name != nil {
		_, err = tx.ExecContext(ctx, "UPDATE projects SET name=$2 WHERE id=$1 AND name<>$2", id, *patch.Name)
	}
	if err == nil && patch.Description != nil {
		err = writeMockDescription(ctx, tx, id, *patch.Description)
	}
	if err == nil && patch.Hostname != nil {
		if *patch.Hostname == "" {
			_, err = tx.ExecContext(ctx, "DELETE FROM mock_hostnames WHERE project_id=$1", id)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO mock_hostnames(project_id,hostname) VALUES ($1,$2)
      ON CONFLICT(project_id) DO UPDATE SET hostname=EXCLUDED.hostname
      WHERE mock_hostnames.hostname<>EXCLUDED.hostname`, id, *patch.Hostname)
		}
	}
	if err != nil {
		var pg *pq.Error
		if errors.As(err, &pg) && pg.Code == "23505" {
			return models.MockAPI{}, storage.ErrConflict
		}
		return models.MockAPI{}, err
	}
	api, err := readMockAPI(ctx, tx, id)
	if err != nil {
		return models.MockAPI{}, err
	}
	if err = tx.Commit(); err != nil {
		return models.MockAPI{}, err
	}
	return api, nil
}

func writeMockDescription(ctx context.Context, tx *sqlx.Tx, id int, value string) error {
	if value == "" {
		_, err := tx.ExecContext(ctx, "DELETE FROM mock_api_descriptions WHERE project_id=$1", id)
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO mock_api_descriptions(project_id,description) VALUES($1,$2)
 ON CONFLICT(project_id) DO UPDATE SET description=EXCLUDED.description
 WHERE mock_api_descriptions.description<>EXCLUDED.description`, id, value)
	return err
}
