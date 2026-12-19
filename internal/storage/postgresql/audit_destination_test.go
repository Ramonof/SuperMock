package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

var auditTarget = models.AuditTarget{Bucket: "company-events", RoleARN: "arn:aws:iam::123456789012:role/logs"}

func TestWorkspaceAuditDestination(t *testing.T) {
	s := auditTestStorage(t, 93)
	ctx := context.Background()
	var legacy int64
	if err := s.db.QueryRow(`INSERT INTO audit_destinations(project_id,bucket) VALUES(1,$1) RETURNING id`, auditTarget.Bucket).Scan(&legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WorkspaceAuditDestination(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	d, err := s.CreateAuditDestination(ctx, auditTarget)
	if err != nil || d.ID == legacy || d.CreatedAt.IsZero() || d.AuditTarget != auditTarget {
		t.Fatal(d, err)
	}
	another := auditTarget
	another.Bucket = "other-bucket"
	if _, err = s.CreateAuditDestination(ctx, another); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if err = s.DeleteAuditDestination(ctx, legacy); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err = s.RequestAuditTest(ctx, legacy); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err = s.RequestAuditTest(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	pending, err := s.WorkspaceAuditDestination(ctx)
	if err != nil || pending.TestRequestedAt == nil || pending.TestCompletedAt != nil {
		t.Fatal(pending, err)
	}
	if err = s.RequestAuditTest(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	same, err := s.WorkspaceAuditDestination(ctx)
	if err != nil || !same.TestRequestedAt.Equal(*pending.TestRequestedAt) {
		t.Fatal(same, err)
	}
	if err = s.DeleteAuditDestination(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	replacement, err := s.CreateAuditDestination(ctx, another)
	if err != nil || replacement.ID == d.ID || replacement.TestRequestedAt != nil {
		t.Fatal(replacement, err)
	}
	if err = s.DeleteAuditDestination(ctx, d.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err = s.RequestAuditTest(ctx, d.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	var count int
	if err = s.db.Get(&count, "SELECT count(*) FROM audit_destinations"); err != nil || count != 2 {
		t.Fatal(count, err)
	}
}
