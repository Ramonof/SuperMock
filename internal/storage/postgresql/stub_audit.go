package postgresql

import (
	"SuperStub/internal/domain/models"
	"context"
	"database/sql"

	"SuperStub/internal/audit"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

// A transaction-local setting ties every row in a batch to its verified
// caller without persisting identity on a pooled database connection.
func (s *Storage) beginAuditedChange(ctx context.Context, options *sql.TxOptions) (*sqlx.Tx, error) {
	tx, err := s.db.BeginTxx(ctx, options)
	if err != nil {
		return nil, err
	}
	if actor := audit.Actor(ctx); actor != "" {
		if _, err := tx.ExecContext(ctx, "SELECT set_config('supermock.audit_actor',$1,true)", actor); err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	return tx, nil
}

func (s *Storage) execAuditedChange(ctx context.Context, query string, args ...any) (sql.Result, error) {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

func (s *Storage) ProjectAuditEvents(ctx context.Context, project int, before int64, limit int, includeResources bool) ([]models.ProjectAuditEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,occurred_at,resource_type,resource_name,COALESCE(protocol,''),COALESCE(stub_id,0),COALESCE(stub_name,''),action,changed_fields,actor
		FROM project_audit_events WHERE project_id=$1 AND ($2::bigint=0 OR id<$2) AND ($4 OR resource_type='stub')
		ORDER BY id DESC LIMIT $3`, project, before, limit, includeResources)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []models.ProjectAuditEvent{}
	for rows.Next() {
		var e models.ProjectAuditEvent
		if err := rows.Scan(&e.ID, &e.OccurredAt, &e.ResourceType, &e.ResourceName, &e.Protocol, &e.StubID, &e.StubName, &e.Action, pq.Array(&e.ChangedFields), &e.Actor); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}
