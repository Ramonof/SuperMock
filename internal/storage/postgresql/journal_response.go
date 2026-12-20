package postgresql

import (
	"SuperStub/internal/domain/models"
	"context"
)

// Insert the request and response together so a concurrent journal cleanup
// cannot leave an orphaned response or attach it to another request.
func (s *Storage) RecordHTTPExchange(ctx context.Context, entry models.RestRequestLog, response *models.JournalResponse) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO rest_request_logs
 (project_id,stub_id,method,path,status,matched,near_misses,validation_issues,graphql_capture,
 request_body,request_fields,binary_body,webhook_trace,webhook_events,recorded_response)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
 ON CONFLICT (webhook_trace) WHERE webhook_trace IS NOT NULL DO NOTHING`,
		entry.ProjectID, entry.StubID, entry.Method, entry.Path, entry.Status, entry.Matched, entry.NearMisses,
		entry.ValidationIssues, entry.GraphQLCapture, entry.RequestBody, entry.RequestFields, entry.BinaryBody,
		entry.WebhookTrace, entry.WebhookEvents, response)
	return err
}
