package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"SuperStub/internal/domain/models"
	"github.com/Masterminds/squirrel"
)

const wireColumns = "j.id,j.request_uuid,j.method,j.path,j.status,j.matched,j.request_fields,j.request_body,j.binary_body,j.created_at AS logged_at"

func (s *Storage) ListWireRequests(ctx context.Context, project string, since *time.Time, limit int, visit func(models.WireJournalEntry) error) (int64, error) {
	// Count only lightweight rows in the window, fetching captured bodies after LIMIT.
	page := journalQuery(project, models.RequestLogFilter{Protocol: "http"}, "id", "COUNT(*) OVER() AS total").OrderBy("created_at DESC", "id DESC")
	if since != nil {
		page = page.Where(squirrel.Gt{"created_at": *since})
	}
	if limit > 0 {
		page = page.Limit(uint64(limit))
	}
	query, args, err := queryBuilder.Select(wireColumns, "page.total").FromSelect(page, "page").Join("rest_request_logs j ON j.id=page.id").OrderBy("j.created_at DESC", "j.id DESC").ToSql()
	if err != nil {
		return 0, err
	}
	rows, err := s.db.QueryxContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var total int64
	for rows.Next() {
		var row struct {
			models.WireJournalEntry
			Total int64 `db:"total"`
		}
		if err := rows.StructScan(&row); err != nil {
			return 0, err
		}
		if err := visit(row.WireJournalEntry); err != nil {
			return 0, err
		}
		total = row.Total
	}
	return total, rows.Err()
}

func (s *Storage) GetWireRequest(ctx context.Context, project, id string) (*models.WireJournalEntry, error) {
	var row models.WireJournalEntry
	err := s.db.GetContext(ctx, &row, "SELECT "+wireColumns+" FROM rest_request_logs j WHERE project_id=$1 AND request_uuid=$2 AND grpc_code IS NULL", project, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *Storage) DeleteWireRequest(ctx context.Context, project, id string) (bool, error) {
	result, err := s.db.ExecContext(ctx, "DELETE FROM rest_request_logs WHERE project_id=$1 AND request_uuid=$2 AND grpc_code IS NULL", project, id)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
