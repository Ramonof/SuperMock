package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/lib/pq"
)

// The project lock blocks new FK references while the current stub rows are
// locked and checked. Keep IDs for matching names, including route swaps.
func (s *Storage) ReplaceWireMappings(ctx context.Context, project int, stubs []models.RestStub, check func([]models.RestStub) error) ([]models.RestStub, error) {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var id int
	err = tx.GetContext(ctx, &id, "SELECT id FROM projects WHERE id=$1 FOR UPDATE", project)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, storage.ErrAppNotFound
	}
	if err != nil {
		return nil, err
	}
	var managed bool
	err = tx.GetContext(ctx, &managed, "SELECT generate_stubs OR generate_document FROM project_openapi_contracts WHERE project_id=$1 FOR UPDATE", project)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if managed {
		return nil, storage.ErrConflict
	}
	var current []models.RestStub
	if err := tx.SelectContext(ctx, &current, "SELECT * FROM reststubs WHERE project_id=$1 ORDER BY id FOR UPDATE", project); err != nil {
		return nil, err
	}
	existing := make(map[string]int, len(current))
	for _, stub := range current {
		if stub.OpenAPISourceKey != nil {
			return nil, storage.ErrConflict
		}
		existing[stub.Name] = stub.ID
	}
	if err := check(current); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "SET CONSTRAINTS reststubs_project_name_unique,reststubs_project_route_unique DEFERRED"); err != nil {
		return nil, err
	}
	for _, stub := range stubs {
		stub.ProjectId = project
		stub.ID = existing[stub.Name]
		query := insertRestStub
		if stub.ID != 0 {
			query = updateRestStub + ", response_sequence_index=0 WHERE project_id=:project_id AND id=:id"
			delete(existing, stub.Name)
		}
		if _, err := tx.NamedExecContext(ctx, query, &stub); err != nil {
			return nil, wireWriteError(err)
		}
	}
	for _, id := range existing {
		if _, err := tx.ExecContext(ctx, "DELETE FROM reststubs WHERE project_id=$1 AND id=$2", project, id); err != nil {
			return nil, err
		}
	}
	// Read the normalized rows before releasing locks. A separate GET after
	// commit could accidentally accept another writer's changes as our own.
	var saved []models.RestStub
	if err := tx.SelectContext(ctx, &saved, "SELECT * FROM reststubs WHERE project_id=$1 ORDER BY id", project); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, wireWriteError(err)
	}
	return saved, nil
}

func wireWriteError(err error) error {
	if rateLimitForeignKeyError(err) {
		return models.ErrUnknownRateLimit
	}
	var pg *pq.Error
	if errors.As(err, &pg) && (pg.Code == "23505" || pg.Code == "23P01") {
		return storage.ErrConflict
	}
	return err
}
