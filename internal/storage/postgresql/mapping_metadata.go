package postgresql

import (
	"context"
	"encoding/json"
	"errors"

	"SuperStub/internal/domain/models"
	"github.com/lib/pq"
)

// Evaluate the same matcher as find-by-metadata against locked rows. Reading
// only annotations avoids loading potentially large response bodies.
func (s *Storage) DeleteStubsByMetadata(ctx context.Context, project int, pattern models.BodyMatcher) (int64, error) {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = lockProjectForWireChange(ctx, tx, project); err != nil {
		return 0, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,request_conditions->'metadata' FROM reststubs
        WHERE project_id=$1 ORDER BY id FOR UPDATE`, project)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []int
	for rows.Next() {
		var id int
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return 0, err
		}
		var metadata models.StubMetadata
		if raw != nil {
			if err := json.Unmarshal(raw, &metadata); err != nil {
				return 0, err
			}
		}
		matched, err := metadata.Matches(pattern)
		if err != nil {
			return 0, err
		}
		if matched {
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(ids) > 0 {
		result, err := tx.ExecContext(ctx, "DELETE FROM reststubs WHERE project_id=$1 AND id=ANY($2)", project, pq.Array(ids))
		if err != nil {
			return 0, err
		}
		count, err := result.RowsAffected()
		if err != nil || count != int64(len(ids)) {
			return 0, errors.New("incomplete stub removal")
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return int64(len(ids)), nil
}
