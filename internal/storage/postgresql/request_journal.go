package postgresql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"SuperStub/internal/domain/models"
	"github.com/Masterminds/squirrel"
)

func (storage *Storage) ResetRestRequests(ctx context.Context, projectID string) error {
	_, err := storage.db.ExecContext(ctx, "DELETE FROM rest_request_logs WHERE project_id = $1", projectID)
	return err
}

func (storage *Storage) DeleteRestRequest(ctx context.Context, project int, id int64) (bool, error) {
	result, err := storage.db.ExecContext(ctx, "DELETE FROM rest_request_logs WHERE project_id=$1 AND id=$2", project, id)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func journalConditions(projectID string, filter models.RequestLogFilter) squirrel.Sqlizer {
	conditions := squirrel.Eq{"project_id": projectID}
	if filter.Method != "" {
		conditions["method"] = filter.Method
	}
	if filter.Path != "" {
		conditions["path"] = filter.Path
	}
	if filter.Status != 0 {
		conditions["status"] = filter.Status
	}
	if filter.Matched != nil {
		conditions["matched"] = *filter.Matched
	}
	clauses := squirrel.And{conditions}
	if filter.Protocol == "grpc" {
		clauses = append(clauses, squirrel.NotEq{"grpc_code": nil})
	}
	if filter.Protocol == "http" {
		clauses = append(clauses, squirrel.Eq{"grpc_code": nil})
	}
	if filter.GrpcCode != nil {
		clauses = append(clauses, squirrel.Eq{"grpc_code": *filter.GrpcCode})
	}
	if filter.Scheme != "" {
		clauses = append(clauses, squirrel.Expr("request_fields->>'scheme' = ?", filter.Scheme))
	}
	if filter.Host != "" {
		clauses = append(clauses, squirrel.Expr("request_fields->>'host' = ?", filter.Host))
	}
	if filter.Port != 0 {
		clauses = append(clauses, squirrel.Expr("request_fields->>'port' = ?", strconv.Itoa(filter.Port)))
	}
	if filter.BodyContains != "" {
		clauses = append(clauses, squirrel.Expr("strpos(request_body, ?) > 0", filter.BodyContains))
	}
	if filter.Search == "" {
		return clauses
	}
	// Search the displayed values, including nested diagnostic strings, without
	// exposing JSON field names or turning user text into a LIKE pattern.
	return append(clauses, squirrel.Expr(`EXISTS (
		SELECT 1 FROM (
			SELECT unnest(ARRAY[method, path, COALESCE(grpc_code::text,status::text), grpc_reason, request_body]) AS value
			UNION ALL
			SELECT diagnostic #>> '{}' FROM jsonb_path_query(
				jsonb_build_array(near_misses, validation_issues, request_fields),
				'strict $.** ?? (@.type() == "string")'
			) AS diagnostic
		) AS searchable
		WHERE strpos(lower(value), lower(?)) > 0
	)`, filter.Search))
}

func journalQuery(projectID string, filter models.RequestLogFilter, columns ...string) squirrel.SelectBuilder {
	return queryBuilder.Select(columns...).From("rest_request_logs").Where(journalConditions(projectID, filter))
}

func (storage *Storage) DeleteFilteredRestRequests(ctx context.Context, projectID string, filter models.RequestLogFilter) (int64, error) {
	if filter == (models.RequestLogFilter{}) {
		return 0, errors.New("request filter required")
	}
	if filter.Rules != nil || filter.Custom != nil {
		if filter.Custom == nil && filter.Rules.BasicAuthCredentials == nil && filter.Rules.URL == nil && len(filter.Rules.BodyPatterns)+len(filter.Rules.Headers)+len(filter.Rules.QueryParameters)+len(filter.Rules.Cookies)+len(filter.Rules.FormParameters)+len(filter.Rules.MultipartPatterns) == 0 {
			return 0, errors.New("recorded request matcher required")
		}
		return storage.deleteMatchingRecords(ctx, projectID, filter)
	}
	query, args, err := queryBuilder.Delete("rest_request_logs").Where(journalConditions(projectID, filter)).ToSql()
	if err != nil {
		return 0, err
	}
	result, err := storage.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

var journalEntryColumns = []string{"id", "webhook_events", "project_id", "stub_id", "grpc_code", "grpc_stub_id", "COALESCE(grpc_reason,'') AS grpc_reason", "method", "path", "status", "matched", "near_misses", "validation_issues", "created_at::text", "graphql_capture IS NOT NULL AS can_convert", "(request_body IS NOT NULL OR binary_body IS NOT NULL) AS has_request_body", "request_fields IS NOT NULL AS has_request_fields"}

func (storage *Storage) ReadGraphQLCapture(ctx context.Context, project int, id int64) (models.RestRequestLog, *models.GraphQLCapture, error) {
	entry := models.RestRequestLog{ID: id, ProjectID: project}
	var data []byte
	err := storage.db.QueryRowContext(ctx, "SELECT method,path,status,graphql_capture FROM rest_request_logs WHERE project_id=$1 AND id=$2", project, id).Scan(&entry.Method, &entry.Path, &entry.Status, &data)
	if err != nil || data == nil {
		return entry, nil, err
	}
	var c models.GraphQLCapture
	err = json.Unmarshal(data, &c)
	return entry, &c, err
}

func (storage *Storage) GetRestRequest(ctx context.Context, project int, id int64) (*models.RestRequestLog, error) {
	query, args, err := queryBuilder.Select(journalEntryColumns...).Columns("request_body", "binary_body", "request_fields", "webhook_messages").From("rest_request_logs").
		Where(squirrel.Eq{"project_id": project, "id": id}).ToSql()
	if err != nil {
		return nil, err
	}
	var entry models.RestRequestLog
	err = storage.db.GetContext(ctx, &entry, query, args...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &entry, nil
}

func (storage *Storage) FindRestRequests(ctx context.Context, projectID string, filter models.RequestLogFilter, limit int) ([]models.RestRequestLog, error) {
	selection := journalQuery(projectID, filter, journalEntryColumns...).OrderBy("rest_request_logs.created_at DESC", "id DESC")
	logs := []models.RestRequestLog{}
	if filter.Rules != nil || filter.Custom != nil {
		if limit <= 0 {
			return logs, nil
		}
		err := storage.readMatchingRecords(ctx, selection, filter, func(entry models.RestRequestLog) bool {
			logs = append(logs, entry)
			return len(logs) < limit
		})
		return logs, err
	}
	query, args, err := selection.Limit(uint64(limit)).ToSql()
	if err != nil {
		return nil, err
	}
	err = storage.db.SelectContext(ctx, &logs, query, args...)
	return logs, err
}

func (storage *Storage) CountRestRequests(ctx context.Context, projectID string, filter models.RequestLogFilter) (int64, error) {
	var count int64
	if filter.Rules != nil || filter.Custom != nil {
		err := storage.readMatchingRecords(ctx, journalQuery(projectID, filter, "id", "method", "path"), filter, func(models.RestRequestLog) bool {
			count++
			return true
		})
		return count, err
	}
	query, args, err := journalQuery(projectID, filter, "COUNT(*)").ToSql()
	if err != nil {
		return 0, err
	}
	err = storage.db.GetContext(ctx, &count, query, args...)
	return count, err
}

func (s *Storage) UpdateWebhookEvent(ctx context.Context, project int, trace string, index int, event models.WebhookEvent) error {
	var messages any
	if event.Messages != nil {
		data, err := json.Marshal(event.Messages)
		if err != nil {
			return err
		}
		messages = string(data)
		event.HasMessages = true
	}
	raw, err := json.Marshal(event)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE rest_request_logs SET webhook_events = jsonb_set(webhook_events, ARRAY[$3::int::text], $4::jsonb, false),
        webhook_messages = CASE WHEN $5::jsonb IS NULL THEN webhook_messages ELSE jsonb_set(COALESCE(webhook_messages,'{}'::jsonb),ARRAY[$3::int::text],$5::jsonb) END
		WHERE project_id=$1 AND webhook_trace=$2 AND $3::int >= 0 AND $3::int < jsonb_array_length(webhook_events)`, project, trace, index, raw, messages)
	return err
}
