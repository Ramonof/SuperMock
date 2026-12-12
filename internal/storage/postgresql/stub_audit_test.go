package postgresql

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
)

func TestStubAuditPaginationIsProjectScoped(t *testing.T) {
	db := journalTestDB(t)
	_, err := db.Exec(`CREATE TEMP TABLE stub_audit_events(id bigint,occurred_at timestamptz DEFAULT now(),project_id int,
		protocol text DEFAULT 'REST',stub_id int DEFAULT 1,stub_name text DEFAULT 'example',action text DEFAULT 'updated',
		changed_fields text[] DEFAULT '{response_body}',actor text);
		CREATE TEMP VIEW project_audit_events AS SELECT *, 'stub'::text AS resource_type,stub_name AS resource_name FROM stub_audit_events;
		INSERT INTO stub_audit_events(id,project_id,actor) VALUES(5,2,'bob'),(4,1,'alice'),(2,2,NULL),(1,1,NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	s := Storage{db: db}
	ctx := context.Background()
	page, err := s.ProjectAuditEvents(ctx, 1, 0, 1, false)
	if err != nil || len(page) != 1 || page[0].ID != 4 || page[0].Actor == nil || *page[0].Actor != "alice" || len(page[0].ChangedFields) != 1 || page[0].ChangedFields[0] != "response_body" {
		t.Fatal(page, err)
	}
	next, err := s.ProjectAuditEvents(ctx, 1, page[0].ID, 5, false)
	if err != nil || len(next) != 1 || next[0].ID != 1 || next[0].Actor != nil {
		t.Fatal(next, err)
	}
	empty, err := s.ProjectAuditEvents(ctx, 3, 0, 10, false)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatal(empty, err)
	}
}

func auditTestStorage(t *testing.T, throughVersion int) *Storage {
	t.Helper()
	db := journalTestDB(t)
	// Isolate the full schema on this test's single pooled connection.
	schema := fmt.Sprintf("stub_audit_writers_%d", time.Now().UnixNano())
	if _, err := db.Exec("DROP TABLE pg_temp.rest_request_logs; CREATE SCHEMA " + schema + "; SET search_path TO " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
	})
	for version := 1; version <= throughVersion; version++ {
		files, err := filepath.Glob(fmt.Sprintf("../../../migrations/%d_*.up.sql", version))
		if err != nil || len(files) != 1 {
			t.Fatal(files, err)
		}
		data, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(string(data)); err != nil {
			t.Fatalf("migration %d: %v", version, err)
		}
	}
	if _, err := db.Exec("INSERT INTO projects(name) VALUES('demo')"); err != nil {
		t.Fatal(err)
	}
	return &Storage{db: db}
}

func TestStubWritersAttributeActorsWithoutPoolLeakage(t *testing.T) {
	s := auditTestStorage(t, 44)
	ctx := context.Background()
	alice := audit.WithActor(ctx, "alice")
	bob := audit.WithActor(ctx, "bob's account")
	stub := models.RestStub{Name: "a", ProjectId: 1, Method: "GET", Path: "/a", Type: "text", QueryParams: "{}"}
	saved, err := s.SaveStub(alice, stub)
	if err != nil {
		t.Fatal(err)
	}
	saved.ResponseBody = "changed"
	if _, err = s.UpdateStub(bob, saved); err != nil {
		t.Fatal(err)
	}
	stub.Name, stub.Path = "b", "/b"
	if err = s.SaveStubs(alice, []models.RestStub{stub, stub}); err == nil {
		t.Fatal("expected import conflict")
	}
	if err = s.SaveStubs(alice, []models.RestStub{stub}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DeleteStub(ctx, "1", "1"); err != nil {
		t.Fatal(err)
	}
	g, err := s.SaveGrpcStub(bob, models.GrpcStub{Name: "g", ProjectId: 1, Path: "svc.Call", ResponseBody: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	g.Name = "new"
	if _, err = s.UpdateGrpcStub(alice, g); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DeleteGrpcStub(ctx, "1", fmt.Sprint(g.ID)); err != nil {
		t.Fatal(err)
	}
	events, err := s.ProjectAuditEvents(ctx, 1, 0, 50, false)
	want := []string{"", "alice", "bob's account", "", "alice", "bob's account", "alice"}
	if err != nil || len(events) != len(want) {
		t.Fatal(events, err)
	}
	for i, e := range events {
		if e.Actor == nil && want[i] != "" || e.Actor != nil && *e.Actor != want[i] {
			t.Fatalf("event %d actor %v, want %q", e.ID, e.Actor, want[i])
		}
	}
}
