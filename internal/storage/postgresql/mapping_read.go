package postgresql

import (
	"SuperStub/internal/domain/models"
	"context"
	"database/sql"
)

// Count and page must refer to the same project snapshot, even for an offset
// past the end. Never load response bodies outside the requested page.
func (s *Storage) MappingPage(ctx context.Context, project, offset, limit int) ([]models.RestStub, int, error) {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	var total int
	if err = tx.GetContext(ctx, &total, "SELECT (SELECT count(*) FROM reststubs WHERE project_id=$1) FROM projects WHERE id=$1", project); err != nil {
		return nil, 0, err
	}
	var rows []models.RestStub
	if limit != 0 && offset < total {
		if err = tx.SelectContext(ctx, &rows, `SELECT * FROM reststubs WHERE project_id=$1 ORDER BY id LIMIT NULLIF($2::integer,-1) OFFSET $3`, project, limit, offset); err != nil {
			return nil, 0, err
		}
	}
	return rows, total, tx.Commit()
}

func (s *Storage) MappingByKey(ctx context.Context, project int, key string) (models.RestStub, error) {
	var row models.RestStub
	err := s.db.GetContext(ctx, &row, "SELECT * FROM reststubs WHERE project_id=$1 AND "+mappingKeyPredicate(key), project, key)
	return row, err
}

// The HTTP layer admits only canonical UUIDs and positive int32 IDs.
func mappingKeyPredicate(key string) string {
	if len(key) == 36 {
		return "mapping_uuid=$2"
	}
	return "id=$2"
}
