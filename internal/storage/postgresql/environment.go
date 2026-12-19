package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"

	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
)

// CreateEnvironment creates all projects and their grants together. Insert in
// name order so concurrent, overlapping requests acquire unique keys in order.
func (s *Storage) CreateEnvironment(ctx context.Context, names map[string]string, owner int) (map[string]int, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	ids := make(map[string]int, len(names))
	for _, name := range slices.Sorted(maps.Values(names)) {
		id, err := insertOwnedProject(ctx, tx, name, owner)
		if err != nil {
			return nil, err
		}
		ids[name] = id
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	result := make(map[string]int, len(names))
	for key, name := range names {
		result[key] = ids[name]
	}
	return result, nil
}

func insertOwnedProject(ctx context.Context, tx *sqlx.Tx, name string, owner int) (int, error) {
	var id int
	err := tx.QueryRowContext(ctx, `INSERT INTO projects(name) VALUES ($1) ON CONFLICT(name) DO NOTHING RETURNING id`, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, storage.ErrConflict
	}
	if err != nil {
		return 0, err
	}
	if owner > 0 {
		if _, err = tx.ExecContext(ctx, `INSERT INTO role_models(user_id,project_id,role) VALUES ($1,$2,'admin')`, owner, id); err != nil {
			return 0, err
		}
	}
	return id, nil
}
