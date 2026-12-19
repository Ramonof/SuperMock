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

const auditEventSelect = `SELECT id,occurred_at,resource_type,resource_name,COALESCE(protocol,''),COALESCE(stub_id,0),COALESCE(stub_name,''),action,changed_fields,actor
	FROM project_audit_events WHERE project_id=$1`

func readAuditRow(rows *sql.Rows, extra ...any) (models.ProjectAuditEvent, error) {
	var e models.ProjectAuditEvent
	fields := []any{&e.ID, &e.OccurredAt, &e.ResourceType, &e.ResourceName, &e.Protocol, &e.StubID, &e.StubName, &e.Action, pq.Array(&e.ChangedFields), &e.Actor}
	err := rows.Scan(append(fields, extra...)...)
	return e, err
}

func (s *Storage) ProjectAuditEvents(ctx context.Context, project int, before int64, limit int, includeResources bool) ([]models.ProjectAuditEvent, error) {
	rows, err := s.db.QueryContext(ctx, auditEventSelect+` AND ($2::bigint=0 OR id<$2) AND ($4 OR resource_type='stub')
		ORDER BY id DESC LIMIT $3`, project, before, limit, includeResources)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []models.ProjectAuditEvent{}
	for rows.Next() {
		e, err := readAuditRow(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

func auditProjectIdentity(ctx context.Context, tx *sql.Tx, project int) ([16]byte, string, string, error) {
	var namespace []byte
	var name, org string
	err := tx.QueryRowContext(ctx, `SELECT uuid_send(instance_id), organisation_name, COALESCE(p.name, 'Project #' || $1::integer)
		FROM audit_export_identity LEFT JOIN projects p ON p.id=$1`, project).Scan(&namespace, &org, &name)
	if err != nil {
		return [16]byte{}, "", "", err
	}
	return [16]byte(namespace), name, org, nil
}

func (s *Storage) ExportProjectAudit(ctx context.Context, project int, includeResources bool, visit func(audit.ExportEvent) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	namespace, name, org, err := auditProjectIdentity(ctx, tx, project)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, auditEventSelect+` AND ($2 OR resource_type='stub') ORDER BY id`, project, includeResources)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		event, err := readAuditRow(rows)
		if err != nil {
			return err
		}
		if err := visit(audit.NewExportEvent(namespace, project, name, org, event)); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Storage) scanAuditedChange(ctx context.Context, query string, args []any, dest ...any) error {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = tx.QueryRowContext(ctx, query, args...).Scan(dest...); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Storage) getAuditedChange(ctx context.Context, dest any, query string, args ...any) error {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = tx.GetContext(ctx, dest, query, args...); err != nil {
		return err
	}
	return tx.Commit()
}
