package postgresql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"github.com/lib/pq"
)

// DeliverAuditBatch stages immutable bytes before the network call. A retry
// following an ambiguous upload or commit writes exactly the same S3 object.
func (s *Storage) DeliverAuditBatch(ctx context.Context, project int, bucket string, upload func(context.Context, string, []byte) error) (int, error) {
	if project <= 0 {
		return 0, errors.New("project required")
	}
	dest, err := s.prepareAuditBatch(ctx, project, bucket, 0, false)
	if err != nil || dest == 0 {
		return 0, err
	}
	return s.sendAuditBatch(ctx, dest, 0, func(ctx context.Context, _ models.AuditTarget, key string, body []byte) error {
		return upload(ctx, key, body)
	})
}

func (s *Storage) DeliverWorkspaceAuditBatch(ctx context.Context, interval time.Duration, force bool, upload audit.Upload) (int, error) {
	if interval <= 0 {
		return 0, errors.New("positive delivery interval required")
	}
	dest, err := s.prepareAuditBatch(ctx, 0, "", interval, force)
	if err != nil || dest == 0 {
		return 0, err
	}
	return s.sendAuditBatch(ctx, dest, interval, upload)
}

func (s *Storage) sendAuditBatch(ctx context.Context, dest int64, interval time.Duration, upload audit.Upload) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var target models.AuditTarget
	var key string
	var body []byte
	var ids pq.Int64Array
	// Only one worker uploads for a destination at a time. Other projects
	// and the normal audit writers can proceed during the upload.
	err = tx.QueryRowContext(ctx, `SELECT pending_key,pending_body,pending_ids,bucket,COALESCE(role_arn,'') FROM audit_destinations
		WHERE id=$1 AND pending_key IS NOT NULL FOR UPDATE`, dest).Scan(&key, &body, &ids, &target.Bucket, &target.RoleARN)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if failure := upload(ctx, target, key, body); failure != nil {
		if interval > 0 {
			if _, err = tx.ExecContext(ctx, `UPDATE audit_destinations SET last_error=$2,next_delivery_at=clock_timestamp()+$3*interval '1 second' WHERE id=$1`, dest, audit.UploadMessage(failure), interval.Seconds()); err != nil {
				return 0, err
			}
			if err = tx.Commit(); err != nil {
				return 0, err
			}
		}
		return 0, failure
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO delivered_audit_events(destination_id,event_id) SELECT $1,unnest($2::bigint[])`, dest, ids)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE audit_destinations SET pending_key=NULL,pending_body=NULL,pending_ids=NULL,last_error=NULL,last_success=clock_timestamp() WHERE id=$1`, dest)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(ids), nil
}

func (s *Storage) prepareAuditBatch(ctx context.Context, project int, bucket string, interval time.Duration, force bool) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var dest int64
	var pending bool
	var since time.Time
	if project == 0 {
		err = tx.QueryRowContext(ctx, `SELECT id, starts_at, pending_key IS NOT NULL FROM audit_destinations
   WHERE project_id IS NULL AND ($1 OR next_delivery_at<=now()) FOR UPDATE SKIP LOCKED`, force).Scan(&dest, &since, &pending)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO audit_destinations(project_id,bucket) VALUES($1,$2) ON CONFLICT DO NOTHING`, project, bucket)
		if err != nil {
			return 0, err
		}
		err = tx.QueryRowContext(ctx, `SELECT id,starts_at,pending_key IS NOT NULL FROM audit_destinations
   WHERE project_id=$1 AND bucket=$2 FOR UPDATE`, project, bucket).Scan(&dest, &since, &pending)
	}
	if err != nil {
		return 0, err
	}
	if pending {
		return dest, tx.Commit()
	}
	namespace, _, org, err := auditProjectIdentity(ctx, tx, project)
	if err != nil {
		return 0, err
	}
	// Sequence numbers can commit out of order. A high-water mark alone
	// would skip an event from an older, still-open transaction.
	rows, err := tx.QueryContext(ctx, `SELECT e.id,e.occurred_at,e.resource_type,e.resource_name,COALESCE(e.protocol,''),COALESCE(e.stub_id,0),
        COALESCE(e.stub_name,''),e.action,e.changed_fields,e.actor,COALESCE(e.project_id,0),COALESCE(p.name, 'Project #' || e.project_id,''),e.workspace_entity_id,
        COALESCE(g.subject_type,''),COALESCE(g.subject_id,''),COALESCE(g.subject_name,''),COALESCE(g.permission,'')
        FROM audit_delivery_events e LEFT JOIN projects p ON p.id=e.project_id
        LEFT JOIN audit_grant_details g ON e.workspace_entity_id IS NOT NULL AND g.event_id=e.id
        WHERE ($1::integer=0 OR e.project_id=$1) AND e.occurred_at >= $2 AND NOT EXISTS
        (SELECT 1 FROM delivered_audit_events d WHERE d.destination_id=$3 AND d.event_id=e.id)
        ORDER BY e.id LIMIT 250`, project, since, dest)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	var ids pq.Int64Array
	var key string
	for rows.Next() {
		var projectID int
		var name string
		var workspaceID sql.NullString
		var subject audit.Entity
		var permission string
		e, err := readAuditRow(rows, &projectID, &name, &workspaceID, &subject.Type, &subject.ID, &subject.Name, &permission)
		if err != nil {
			return 0, err
		}
		event := audit.NewExportEvent(namespace, projectID, name, org, e)
		if workspaceID.Valid {
			event.Entity = audit.Entity{ID: workspaceID.String, Name: e.ResourceName, Type: e.ResourceType}
			event.Parent = event.Organisation
			event.Action = e.Action
			if permission != "" {
				event.Subject = &subject
				event.Permission = &audit.PermissionSet{Permissions: []audit.Permission{{ID: e.ResourceType + ":" + permission, FriendlyID: permission}}}
			}
		}
		if len(ids) == 0 {
			key = event.Timestamp.Format("2006-01/02/2006-01-02T15-04-05Z") + "-" + event.EventID
			// An operator can use the same bucket for a project and its workspace.
			// Distinct batches may start with the same event.
			if project == 0 {
				key += "-workspace-" + strconv.FormatInt(dest, 10)
			}
			key += ".json"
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
		if project == 0 {
			if _, err = tx.ExecContext(ctx, `UPDATE audit_destinations SET next_delivery_at=clock_timestamp()+$2*interval '1 second' WHERE id=$1`, dest, interval.Seconds()); err != nil {
				return 0, err
			}
		}
		return 0, tx.Commit()
	}
	_, err = tx.ExecContext(ctx, `UPDATE audit_destinations SET pending_key=$2,pending_body=$3,pending_ids=$4,next_delivery_at=now() WHERE id=$1`, dest, key, body.Bytes(), ids)
	if err != nil {
		return 0, err
	}
	return dest, tx.Commit()
}

// ProcessAuditTest locks the destination until the check finishes. Deletion
// therefore cannot return success while a test is still uploading.
func (s *Storage) ProcessAuditTest(ctx context.Context, upload audit.Upload) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var target models.AuditTarget
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT id,bucket,role_arn FROM audit_destinations
  WHERE project_id IS NULL AND test_requested_at IS NOT NULL AND test_completed_at IS NULL FOR UPDATE SKIP LOCKED`).Scan(&id, &target.Bucket, &target.RoleARN)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	failure := upload(ctx, target, audit.TestKey, []byte("SuperMock audit delivery test\n"))
	var message *string
	if failure != nil {
		m := audit.UploadMessage(failure)
		message = &m
	}
	if _, err = tx.ExecContext(ctx, `UPDATE audit_destinations SET test_completed_at=clock_timestamp(),test_error=$2 WHERE id=$1`, id, message); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, failure
}
