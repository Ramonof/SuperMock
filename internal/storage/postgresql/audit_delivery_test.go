package postgresql

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"testing"
	"time"

	"SuperStub/internal/audit"
	"github.com/lib/pq"
)

func TestAuditDeliveryRetriesAnImmutableBatchAndDrainsBacklog(t *testing.T) {
	s := auditTestStorage(t, 94)
	ctx := context.Background()
	exec := func(query string) {
		t.Helper()
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO project_resource_audit_events(project_id,resource_type,resource_name,action,occurred_at)
		VALUES(1,'setting','old','created',now()-interval '8 days'),(2,'setting','other','created',now());
		INSERT INTO project_resource_audit_events(project_id,resource_type,resource_name,action)
		SELECT 1,'setting','Change ' || n,'updated' FROM generate_series(1,251) n`)
	var key string
	var body []byte
	lostResponse := errors.New("connection closed after upload")
	n, err := s.DeliverAuditBatch(ctx, 1, "bucket", func(_ context.Context, k string, b []byte) error {
		key, body = k, bytes.Clone(b)
		return lostResponse
	})
	if !errors.Is(err, lostResponse) || n != 0 || bytes.Count(body, []byte("\n")) != 250 ||
		!regexp.MustCompile(`^[0-9]{4}-[0-9]{2}/[0-9]{2}/.+\.json$`).MatchString(key) {
		t.Fatal(n, err, key)
	}
	exec(`UPDATE projects SET name='Renamed' WHERE id=1;
        UPDATE audit_export_identity SET organisation_name='Example Ltd';
		INSERT INTO project_resource_audit_events(id,project_id,resource_type,resource_name,action)
		VALUES(0,1,'setting','Late commit','created')`)
	n, err = s.DeliverAuditBatch(ctx, 1, "bucket", func(_ context.Context, k string, b []byte) error {
		if k != key || !bytes.Equal(b, body) {
			t.Fatal("retry changed S3 key or contents")
		}
		for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
			var e audit.ExportEvent
			if err := json.Unmarshal(line, &e); err != nil || e.Parent.ID != "1" || e.Parent.Name != "demo" || e.Organisation.Name != "SuperMock" || e.Action != "UPDATE" {
				t.Fatal(e, err)
			}
		}
		return nil
	})
	if err != nil || n != 250 {
		t.Fatal(n, err)
	}
	n, err = s.DeliverAuditBatch(ctx, 1, "bucket", func(_ context.Context, k string, b []byte) error {
		if k == key || !bytes.Contains(b, []byte("Example Ltd")) || !bytes.Contains(b, []byte("Late commit")) || !bytes.Contains(b, []byte("Change 251")) {
			t.Fatal(k, string(b))
		}
		return nil
	})
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	n, err = s.DeliverAuditBatch(ctx, 1, "bucket", func(context.Context, string, []byte) error { t.Fatal("empty upload"); return nil })
	if err != nil || n != 0 {
		t.Fatal(n, err)
	}
	n, err = s.DeliverAuditBatch(ctx, 1, "different-bucket", func(context.Context, string, []byte) error { return nil })
	if err != nil || n != 250 {
		t.Fatal("new destination did not get its own backlog", n, err)
	}
}

func TestAuditDeliverySerializesWorkersPerDestination(t *testing.T) {
	s := auditTestStorage(t, 94)
	second := &Storage{db: journalTestDB(t)}
	var schema string
	if err := s.db.Get(&schema, "SELECT current_schema()"); err != nil {
		t.Fatal(err)
	}
	if _, err := second.db.Exec("SET search_path TO " + pq.QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO project_resource_audit_events(project_id,resource_type,resource_name,action)
		VALUES(1,'setting','example','created')`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	results := make(chan error, 1)
	go func() {
		_, err := s.DeliverAuditBatch(ctx, 1, "bucket", func(context.Context, string, []byte) error {
			close(started)
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		results <- err
	}()
	select {
	case <-started:
	case err := <-results:
		t.Fatalf("first worker failed: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := second.db.Exec("SET lock_timeout='200ms'"); err != nil {
		t.Fatal(err)
	}
	rejectDuplicate := func(context.Context, string, []byte) error { return errors.New("second worker uploaded a duplicate") }
	_, err := second.DeliverAuditBatch(ctx, 1, "bucket", rejectDuplicate)
	var lockErr *pq.Error
	if !errors.As(err, &lockErr) || lockErr.Code != "55P03" {
		t.Fatalf("expected destination to stay locked during upload, got %v", err)
	}
	close(release)
	if err := <-results; err != nil {
		t.Fatal(err)
	}
	if n, err := second.DeliverAuditBatch(ctx, 1, "bucket", rejectDuplicate); n != 0 || err != nil {
		t.Fatal(n, err)
	}
}
