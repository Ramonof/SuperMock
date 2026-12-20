package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"SuperStub/internal/domain/models"
	"github.com/Masterminds/squirrel"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

const wireRequestColumns = "j.id,j.request_uuid,j.method,j.path,j.status,j.matched,j.request_fields,j.request_body,j.binary_body,j.created_at AS logged_at"
const wireColumns = wireRequestColumns + ",j.recorded_response"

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

func wireCandidates(project string, filter models.RequestLogFilter) squirrel.SelectBuilder {
	filter.Protocol = "http"
	// Find and remove return only requests. Avoid fetching or decoding
	// potentially large response bodies for every candidate in the journal.
	return queryBuilder.Select(wireRequestColumns).From("rest_request_logs j").Where(journalConditions(project, filter))
}

func (s *Storage) FindWireRequests(ctx context.Context, project string, filter models.RequestLogFilter, visit func(models.WireJournalEntry) error) error {
	query, args, err := wireCandidates(project, filter).OrderBy("j.created_at DESC", "j.id DESC").ToSql()
	if err != nil {
		return err
	}
	rows, err := s.db.QueryxContext(ctx, query, args...)
	if err != nil {
		return err
	}
	_, err = visitWireMatches(ctx, rows, filter, visit)
	return err
}

func visitWireMatches(ctx context.Context, rows *sqlx.Rows, filter models.RequestLogFilter, visit func(models.WireJournalEntry) error) (int, error) {
	scanned := 0
	defer rows.Close()
	for rows.Next() {
		scanned++
		if err := ctx.Err(); err != nil {
			return scanned, err
		}
		var row models.WireJournalEntry
		if err := rows.StructScan(&row); err != nil {
			return scanned, err
		}
		ok, err := matchesJournalEntry(ctx, filter, row.RestRequestLog)
		if err != nil {
			return scanned, err
		}
		if ok {
			if err := visit(row); err != nil {
				return scanned, err
			}
		}
	}
	return scanned, rows.Err()
}

func (s *Storage) RemoveWireRequests(ctx context.Context, project string, filter models.RequestLogFilter, visit func(models.WireJournalEntry) error) error {
	filter.Protocol = "http"
	if filter == (models.RequestLogFilter{Protocol: "http"}) {
		return errors.New("missing request criteria")
	}
	query, args, err := wireCandidates(project, filter).OrderBy("j.id").Suffix("FOR UPDATE").ToSql()
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Hold a fixed candidate set, lock in the same order as metadata removal,
	// and bound the size of each DELETE even for very large journals.
	if _, err = tx.ExecContext(ctx, "DECLARE wire_requests NO SCROLL CURSOR FOR "+query, args...); err != nil {
		return err
	}
	for {
		rows, err := tx.QueryxContext(ctx, "FETCH FORWARD 128 FROM wire_requests")
		if err != nil {
			return err
		}
		var ids []int64
		n, err := visitWireMatches(ctx, rows, filter, func(entry models.WireJournalEntry) error {
			if err := visit(entry); err != nil {
				return err
			}
			ids = append(ids, entry.ID)
			return nil
		})
		if err != nil {
			return err
		}
		if n == 0 {
			break
		}
		if len(ids) == 0 {
			continue
		}
		result, err := tx.ExecContext(ctx, "DELETE FROM rest_request_logs WHERE project_id=$1 AND grpc_code IS NULL AND id=ANY($2)", project, pq.Array(ids))
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil || affected != int64(len(ids)) {
			return errors.New("incomplete journal deletion")
		}
	}
	return tx.Commit()
}
