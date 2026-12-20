package postgresql

import (
	"context"
	"errors"
	"time"

	"SuperStub/internal/domain/models"
	"github.com/lib/pq"
)

// Use the annotations recorded on each matched request. The original stub
// may already have been changed or deleted. A failed result writer rolls
// back the whole removal.
func (s *Storage) RemoveRequestsByMetadata(ctx context.Context, project int, pattern models.BodyMatcher, visit func(models.RestRequestLog, time.Time) error) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id,method,path,request_fields,request_body,binary_body,created_at
        FROM rest_request_logs WHERE project_id=$1 AND matched AND grpc_code IS NULL AND request_fields ? 'stubMetadata'
        ORDER BY id FOR UPDATE`, project)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var entry models.RestRequestLog
		var created time.Time
		if err := rows.Scan(&entry.ID, &entry.Method, &entry.Path, &entry.RequestFields, &entry.RequestBody, &entry.BinaryBody, &created); err != nil {
			return err
		}
		if entry.RequestFields == nil || len(entry.RequestFields.StubMetadata) == 0 {
			continue
		}
		match, err := entry.RequestFields.StubMetadata.Matches(pattern)
		if err != nil {
			return err
		}
		if !match {
			continue
		}
		if err = visit(entry, created); err != nil {
			return err
		}
		ids = append(ids, entry.ID)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(ids) > 0 {
		result, err := tx.ExecContext(ctx, `DELETE FROM rest_request_logs WHERE project_id=$1 AND id=ANY($2)`, project, pq.Array(ids))
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n != int64(len(ids)) {
			return errors.New("incomplete request removal")
		}
	}
	return tx.Commit()
}
