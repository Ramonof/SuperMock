package postgresql

import (
	"context"
	"database/sql"
)

func (s *Storage) DeleteMapping(ctx context.Context, project int, key string) error {
	result, err := s.execAuditedChange(ctx, "DELETE FROM reststubs WHERE project_id=$1 AND "+mappingKeyPredicate(key), project, key)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return sql.ErrNoRows
	}
	return err
}
