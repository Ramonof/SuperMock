package postgresql

import (
	"SuperStub/internal/domain/models"
	"context"
	"github.com/lib/pq"
)

func (s *Storage) StubAuditEvents(ctx context.Context, project int, before int64, limit int) ([]models.StubAuditEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,occurred_at,protocol,stub_id,stub_name,action,changed_fields,actor
		FROM stub_audit_events WHERE project_id=$1 AND ($2::bigint=0 OR id<$2)
		ORDER BY id DESC LIMIT $3`, project, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []models.StubAuditEvent{}
	for rows.Next() {
		var e models.StubAuditEvent
		if err := rows.Scan(&e.ID, &e.OccurredAt, &e.Protocol, &e.StubID, &e.StubName, &e.Action, pq.Array(&e.ChangedFields), &e.Actor); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}
