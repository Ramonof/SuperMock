package postgresql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"SuperStub/internal/audit"
	"github.com/lib/pq"
)

// DeliverAuditBatch stages immutable bytes before the network call. A retry
// following an ambiguous upload or commit writes exactly the same S3 object.
func (s *Storage) DeliverAuditBatch(ctx context.Context, project int, bucket string, upload func(context.Context, string, []byte) error) (int, error) {
	dest, err := s.prepareAuditBatch(ctx, project, bucket)
	if err != nil || dest == 0 {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var key string
	var body []byte
	var ids pq.Int64Array
	// Only one worker uploads for a destination at a time. Other projects
	// and the normal audit writers can proceed during the upload.
	err = tx.QueryRowContext(ctx, `SELECT pending_key,pending_body,pending_ids FROM audit_destinations
		WHERE id=$1 AND pending_key IS NOT NULL FOR UPDATE`, dest).Scan(&key, &body, &ids)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if err := upload(ctx, key, body); err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO delivered_audit_events(destination_id,event_id) SELECT $1,unnest($2::bigint[])`, dest, ids)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE audit_destinations SET pending_key=NULL,pending_body=NULL,pending_ids=NULL WHERE id=$1`, dest)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(ids), nil
}

func (s *Storage) prepareAuditBatch(ctx context.Context, project int, bucket string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_destinations(project_id,bucket) VALUES($1,$2) ON CONFLICT DO NOTHING`, project, bucket)
	if err != nil {
		return 0, err
	}
	var dest int64
	var pending bool
	var since time.Time
	err = tx.QueryRowContext(ctx, `SELECT id,starts_at,pending_key IS NOT NULL FROM audit_destinations
		WHERE project_id=$1 AND bucket=$2 FOR UPDATE`, project, bucket).Scan(&dest, &since, &pending)
	if err != nil {
		return 0, err
	}
	if pending {
		return dest, tx.Commit()
	}
	namespace, name, org, err := auditProjectIdentity(ctx, tx, project)
	if err != nil {
		return 0, err
	}
	// Sequence numbers can commit out of order. A high-water mark alone
	// would skip an event from an older, still-open transaction.
	rows, err := tx.QueryContext(ctx, auditEventSelect+` AND occurred_at >= $2 AND NOT EXISTS
		(SELECT 1 FROM delivered_audit_events d WHERE d.destination_id=$3 AND d.event_id=project_audit_events.id)
		ORDER BY id LIMIT 250`, project, since, dest)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	var ids pq.Int64Array
	var key string
	for rows.Next() {
		e, err := readAuditRow(rows)
		if err != nil {
			return 0, err
		}
		event := audit.NewExportEvent(namespace, project, name, org, e)
		if len(ids) == 0 {
			key = event.Timestamp.Format("2006-01/02/2006-01-02T15-04-05Z") + "-" + event.EventID + ".json"
		}
		if err := encoder.Encode(event); err != nil {
			return 0, err
		}
		ids = append(ids, e.ID)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, tx.Commit()
	}
	_, err = tx.ExecContext(ctx, `UPDATE audit_destinations SET pending_key=$2,pending_body=$3,pending_ids=$4 WHERE id=$1`, dest, key, body.Bytes(), ids)
	if err != nil {
		return 0, err
	}
	return dest, tx.Commit()
}
