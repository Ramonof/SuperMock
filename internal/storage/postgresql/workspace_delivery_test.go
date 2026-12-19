package postgresql

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
)

func TestWorkspaceAuditDelivery(t *testing.T) {
	s := auditTestStorage(t, 96)
	ctx := context.Background()
	reject := func(context.Context, models.AuditTarget, string, []byte) error {
		t.Fatal("unexpected upload")
		return nil
	}
	deliver := func(force bool, send audit.Upload, want int, wantErr error) {
		t.Helper()
		n, err := s.DeliverWorkspaceAuditBatch(ctx, 10*time.Minute, force, send)
		if n != want || !errors.Is(err, wantErr) {
			t.Fatalf("got %d, %v", n, err)
		}
	}
	status := func() models.AuditDestination {
		d, err := s.WorkspaceAuditDestination(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	deliver(true, reject, 0, nil)
	d, err := s.CreateAuditDestination(ctx, auditTarget)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO projects(name) VALUES('second');
  INSERT INTO stub_audit_events(project_id,protocol,stub_id,stub_name,action,occurred_at)
  VALUES(1,'REST',1,'old','created',now()-interval '8 days'),(1,'REST',2,'first','created',now());
  INSERT INTO project_resource_audit_events(project_id,resource_type,resource_name,action)
  VALUES(2,'setting','new','updated'),(37,'setting','removed project','deleted')`); err != nil {
		t.Fatal(err)
	}
	var staged []byte
	var key string
	failure := errors.New("secret upstream diagnostic")
	deliver(false, func(_ context.Context, target models.AuditTarget, k string, b []byte) error {
		if target != auditTarget {
			t.Fatal(target)
		}
		if !strings.Contains(k, "-workspace-") {
			t.Fatal("shared S3 object name", k)
		}
		staged, key = bytes.Clone(b), k
		return failure
	}, 0, failure)
	state := status()
	if state.LastSuccess != nil || state.LastError == nil || strings.Contains(*state.LastError, "secret") {
		t.Fatal(state)
	}
	deliver(false, reject, 0, nil)
	if _, err = s.db.Exec(`UPDATE projects SET name='changed' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	deliver(true, func(_ context.Context, target models.AuditTarget, k string, b []byte) error {
		if !bytes.Equal(b, staged) || k != key || target != auditTarget {
			t.Fatal("batch changed")
		}
		rows := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
		if len(rows) != 6 {
			t.Fatal(len(rows))
		}
		for i, want := range []string{"SuperMock", "SuperMock", "SuperMock", "demo", "second", "Project #37"} {
			var event audit.ExportEvent
			if json.Unmarshal(rows[i], &event) != nil || event.Parent.Name != want {
				t.Fatal(event)
			}
		}
		return nil
	}, 6, nil)
	state = status()
	if state.LastSuccess == nil || state.LastError != nil {
		t.Fatal(state)
	}
	deliver(true, func(_ context.Context, _ models.AuditTarget, _ string, b []byte) error {
		var event audit.ExportEvent
		if json.Unmarshal(b, &event) != nil || event.Entity.Type != "MOCK_API" || event.Entity.Name != "changed" || event.Action != "UPDATE" {
			t.Fatal(event)
		}
		return nil
	}, 1, nil)
	state = status()
	deliver(true, reject, 0, nil)
	if _, err = s.db.Exec(`INSERT INTO project_resource_audit_events(id,project_id,resource_type,resource_name,action)
  VALUES(0,2,'setting','committed late','updated')`); err != nil {
		t.Fatal(err)
	}
	deliver(false, reject, 0, nil)
	deliver(true, func(context.Context, models.AuditTarget, string, []byte) error { return audit.ErrAssumeRole }, 0, audit.ErrAssumeRole)
	after := status()
	if !after.LastSuccess.Equal(*state.LastSuccess) || after.LastError == nil || !strings.Contains(*after.LastError, "IAM") {
		t.Fatal(after)
	}
	if err = s.DeleteAuditDestination(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	deliver(true, reject, 0, nil)
}

func TestWorkspaceAuditTestObject(t *testing.T) {
	s := auditTestStorage(t, 96)
	ctx := context.Background()
	d, err := s.CreateAuditDestination(ctx, auditTarget)
	if err != nil {
		t.Fatal(err)
	}
	send := func(_ context.Context, target models.AuditTarget, key string, body []byte) error {
		if target != auditTarget || key != audit.TestKey || string(body) != "SuperMock audit delivery test\n" {
			t.Fatal("unexpected test object")
		}
		return nil
	}
	if ok, err := s.ProcessAuditTest(ctx, send); err != nil || ok {
		t.Fatal(ok, err)
	}
	if err = s.RequestAuditTest(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ProcessAuditTest(ctx, func(context.Context, models.AuditTarget, string, []byte) error { return audit.ErrAssumeRole }); !ok || !errors.Is(err, audit.ErrAssumeRole) {
		t.Fatal(ok, err)
	}
	failed, err := s.WorkspaceAuditDestination(ctx)
	if err != nil || failed.TestCompletedAt == nil || failed.TestError == nil || failed.LastError != nil {
		t.Fatal(failed, err)
	}
	if err = s.RequestAuditTest(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ProcessAuditTest(ctx, send); err != nil || !ok {
		t.Fatal(ok, err)
	}
	passed, err := s.WorkspaceAuditDestination(ctx)
	if err != nil || passed.TestCompletedAt == nil || passed.TestError != nil || passed.LastSuccess != nil {
		t.Fatal(passed, err)
	}
	if ok, err := s.ProcessAuditTest(ctx, send); err != nil || ok {
		t.Fatal(ok, err)
	}
}
