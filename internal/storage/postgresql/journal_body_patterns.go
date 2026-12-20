package postgresql

import (
	"context"
	"net/http"

	"SuperStub/internal/domain/models"
	"github.com/Masterminds/squirrel"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

func recordedFieldsQuery(selection squirrel.SelectBuilder, filter models.RequestLogFilter) (string, []any, error) {
	needsBody, needsFields := requiredCapture(filter.Rules)
	if filter.Custom != nil {
		selection = selection.Where("grpc_code IS NULL")
	}
	if needsBody {
		selection = selection.Columns("request_body", "binary_body").Where("(request_body IS NOT NULL OR binary_body IS NOT NULL)")
	} else if reader, ok := filter.Custom.(interface{ NeedsRequestBody() bool }); ok && reader.NeedsRequestBody() {
		// Keep rows without captured bodies for other branches of an OR filter.
		selection = selection.Columns("request_body", "binary_body")
	}
	if needsFields {
		selection = selection.Column("request_fields").Where("request_fields IS NOT NULL")
	} else if filter.Custom != nil {
		selection = selection.Column("request_fields")
	}
	return selection.ToSql()
}

func (s *Storage) readMatchingRecords(ctx context.Context, selection squirrel.SelectBuilder, filter models.RequestLogFilter, visit func(models.RestRequestLog) bool) error {
	query, args, err := recordedFieldsQuery(selection, filter)
	if err != nil {
		return err
	}
	rows, err := s.db.QueryxContext(ctx, query, args...)
	if err != nil {
		return err
	}
	_, err = visitMatchingRecords(ctx, rows, filter, visit)
	return err
}

// The caller can stop at the requested result limit. Full bodies stay out
// of the returned summaries and are released as each row is processed.
func visitMatchingRecords(ctx context.Context, rows *sqlx.Rows, filter models.RequestLogFilter, visit func(models.RestRequestLog) bool) (int, error) {
	defer rows.Close()
	scanned := 0
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return scanned, err
		}
		var entry models.RestRequestLog
		if err := rows.StructScan(&entry); err != nil {
			return scanned, err
		}
		scanned++
		matched, err := matchesJournalEntry(ctx, filter, entry)
		if err != nil {
			return scanned, err
		}
		if !matched {
			continue
		}
		entry.RequestBody, entry.BinaryBody, entry.RequestFields = nil, nil, nil
		if !visit(entry) {
			break
		}
	}
	return scanned, rows.Err()
}

func (s *Storage) deleteMatchingRecords(ctx context.Context, projectID string, filter models.RequestLogFilter) (int64, error) {
	query, args, err := recordedFieldsQuery(journalQuery(projectID, filter, "id", "method", "path").OrderBy("id"), filter)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	// A cursor keeps the candidate set fixed and limits memory while the
	// transaction deletes matching rows from the same table.
	if _, err := tx.ExecContext(ctx, "DECLARE candidates NO SCROLL CURSOR FOR "+query, args...); err != nil {
		return 0, err
	}
	var deleted int64
	for {
		rows, err := tx.QueryxContext(ctx, "FETCH FORWARD 128 FROM candidates")
		if err != nil {
			return 0, err
		}
		var ids []int64
		scanned, err := visitMatchingRecords(ctx, rows, filter, func(entry models.RestRequestLog) bool {
			ids = append(ids, entry.ID)
			return true
		})
		if err != nil {
			return 0, err
		}
		if scanned == 0 {
			break
		}
		if len(ids) > 0 {
			result, err := tx.ExecContext(ctx, "DELETE FROM rest_request_logs WHERE project_id=$1 AND id=ANY($2)", projectID, pq.Array(ids))
			if err != nil {
				return 0, err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return 0, err
			}
			deleted += n
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return deleted, nil
}

func requiredCapture(rules *models.RequestConditions) (body, fields bool) {
	if rules == nil {
		return false, false
	}
	contentType := len(rules.FormParameters)+len(rules.MultipartPatterns) > 0
	return contentType || len(rules.BodyPatterns) > 0, contentType || rules.ClientIP != nil || rules.BasicAuthCredentials != nil || rules.URL != nil || len(rules.Headers)+len(rules.QueryParameters)+len(rules.Cookies) > 0
}

func matchesJournalEntry(ctx context.Context, filter models.RequestLogFilter, entry models.RestRequestLog) (bool, error) {
	rules := filter.Rules
	needsBody, needsFields := requiredCapture(rules)
	if (needsBody && entry.RequestBody == nil && entry.BinaryBody == nil) || (needsFields && entry.RequestFields == nil) {
		return false, nil
	}
	if rules != nil && entry.RequestFields != nil && !entry.RequestFields.Matches(rules) {
		return false, nil
	}
	var body []byte
	if entry.BinaryBody != nil {
		body = *entry.BinaryBody
	} else if entry.RequestBody != nil {
		body = []byte(*entry.RequestBody)
	}
	if body != nil && rules != nil {
		var contentType string
		if entry.RequestFields != nil {
			contentType = http.Header(entry.RequestFields.Headers).Get("Content-Type")
		}
		if !models.NewRequestBody(body, contentType).Matches(rules) {
			return false, nil
		}
	}

	if filter.Custom != nil {
		return filter.Custom.MatchRecord(ctx, entry)
	}
	return true, nil
}
