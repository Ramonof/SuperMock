package postgresql

import (
	"context"
	"database/sql"
	"errors"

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

func (s *Storage) DeleteAllMappings(ctx context.Context, project int) error {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Block new FK references until the entire set has been removed.
	if err = lockProjectForWireChange(ctx, tx, project); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM reststubs WHERE project_id=$1", project); err != nil {
		return err
	}
	var remaining bool
	if err = tx.GetContext(ctx, &remaining, "SELECT EXISTS(SELECT FROM reststubs WHERE project_id=$1)", project); err != nil {
		return err
	}
	if remaining {
		return errors.New("incomplete mapping removal")
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM rest_mapping_defaults WHERE project_id=$1", project); err != nil {
		return err
	}
	return tx.Commit()
}
