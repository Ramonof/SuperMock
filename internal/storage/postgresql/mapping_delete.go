package postgresql

import (
	"context"
	"database/sql"

	"github.com/lib/pq"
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

// RemoveMappings records one project version. A missing key, an ID belonging
// to another project or two aliases of one stub must not yield a partial edit.
func (s *Storage) RemoveMappings(ctx context.Context, project int, keys []string) error {
	if len(keys) == 0 {
		return sql.ErrNoRows
	}
	var ids, uuids []string
	for _, key := range keys {
		if len(key) == 36 {
			uuids = append(uuids, key)
		} else {
			ids = append(ids, key)
		}
	}
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM reststubs WHERE project_id=$1
  AND (id=ANY($2::integer[]) OR mapping_uuid=ANY($3::uuid[]))`, project, pq.Array(ids), pq.Array(uuids))
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != int64(len(keys)) {
		return sql.ErrNoRows
	}
	return tx.Commit()
}
