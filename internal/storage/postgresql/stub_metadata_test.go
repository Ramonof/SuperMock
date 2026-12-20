package postgresql

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"github.com/lib/pq"
)

func TestStubMetadataPersistenceAndUniqueRoute(t *testing.T) {
	s := auditTestStorage(t, 105)
	ctx := audit.WithActor(context.Background(), "editor")
	stub := models.RestStub{Name: "first", ProjectId: 1, Method: "GET", Path: "/items", Type: "text", ResponseBody: "ok", ResponseHeaders: "{}", ResponseStatus: 200, ResponseSequence: "[]", QueryParams: "{}", RequestConditions: &models.RequestConditions{Metadata: models.StubMetadata{"id": json.RawMessage("9007199254740993")}}}
	if _, err := s.SaveStub(ctx, stub); err != nil {
		t.Fatal(err)
	}
	stub.Name = "another"
	stub.RequestConditions = nil
	if _, err := s.SaveStub(ctx, stub); err == nil {
		t.Fatal("metadata changed route uniqueness")
	}
	rows, err := s.Stubs(ctx, "1")
	if err != nil || len(rows) != 1 || string(rows[0].RequestConditions.Metadata["id"]) != "9007199254740993" {
		t.Fatal(rows, err)
	}
	rows[0].RequestConditions.Metadata["team"] = json.RawMessage(`"ops"`)
	got, err := s.UpdateStub(ctx, rows[0])
	if err != nil || string(got.RequestConditions.Metadata["team"]) != `"ops"` {
		t.Fatal(got, err)
	}
}

func TestStubMetadataUpgradeExistingWorkspaces(t *testing.T) {
	s := auditTestStorage(t, 104)
	var child string
	if err := s.db.Get(&child, `SELECT 'sm_personal_'||replace(gen_random_uuid()::text,'-','')`); err != nil {
		t.Fatal(err)
	}
	schema := pq.QuoteIdentifier(child)
	if _, err := s.db.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	defer s.db.Exec("DROP SCHEMA " + schema + " CASCADE")
	var constraint string
	if err := s.db.Get(&constraint, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid='reststubs'::regclass AND conname='reststubs_project_route_unique'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("CREATE TABLE " + schema + ".reststubs (LIKE reststubs, CONSTRAINT reststubs_project_route_unique " + constraint + ")"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO workspace_accounts(user_id,username,personal_schema) VALUES(42,'isolated',$1)`, child); err != nil {
		t.Fatal(err)
	}
	for _, direction := range []string{"up", "down", "up"} {
		data, err := os.ReadFile("../../../migrations/105_stub_metadata." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.db.Exec(string(data)); err != nil {
			t.Fatal(err)
		}
		var updated bool
		if err = s.db.Get(&updated, `SELECT position('metadata' in pg_get_constraintdef(oid))>0 FROM pg_constraint WHERE conrelid=$1::regclass AND conname='reststubs_project_route_unique'`, child+".reststubs"); err != nil || updated != (direction == "up") {
			t.Fatal(direction, updated, err)
		}
	}
}

func TestStubMetadataRemoveIsAtomicAndProjectScoped(t *testing.T) {
	s := auditTestStorage(t, 105)
	ctx := audit.WithActor(context.Background(), "tester")
	if _, err := s.db.Exec(`INSERT INTO projects(name) VALUES ('other')`); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		project   int
		name, tag string
	}{{1, "a", "ci"}, {1, "b", "ci"}, {1, "c", "keep"}, {1, "d", ""}, {2, "a", "ci"}} {
		stub := models.RestStub{ProjectId: x.project, Name: x.name, Method: "GET", Path: "/" + x.name, Type: "text", ResponseStatus: 200, QueryParams: "{}", ResponseHeaders: "{}", ResponseSequence: "[]"}
		if x.tag != "" {
			v, _ := json.Marshal(x.tag)
			stub.RequestConditions = &models.RequestConditions{Metadata: models.StubMetadata{"suite": v}}
		}
		if _, err := s.SaveStub(ctx, stub); err != nil {
			t.Fatal(err)
		}
	}
	var pattern models.BodyMatcher
	if err := json.Unmarshal([]byte(`{"matchesJsonPath":{"expression":"$.suite","equalTo":"ci"}}`), &pattern); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE FUNCTION block_second_delete() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN IF OLD.name='b' THEN RETURN NULL; END IF; RETURN OLD; END $$;
        CREATE TRIGGER protect_stub BEFORE DELETE ON reststubs FOR EACH ROW EXECUTE FUNCTION block_second_delete()`); err != nil {
		t.Fatal(err)
	}
	if n, err := s.DeleteStubsByMetadata(ctx, 1, pattern); err == nil || n != 0 {
		t.Fatal(n, err)
	}
	if rows, err := s.Stubs(ctx, "1"); err != nil || len(rows) != 4 {
		t.Fatal("partial deletion", rows, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER protect_stub ON reststubs"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.DeleteStubsByMetadata(audit.WithActor(ctx, "cleanup"), 1, pattern); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	rows, err := s.Stubs(ctx, "1")
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	for _, row := range rows {
		if row.Name != "c" && row.Name != "d" {
			t.Fatal(row)
		}
	}
	if rows, err := s.Stubs(ctx, "2"); err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	events, err := s.ProjectAuditEvents(ctx, 1, 0, 50, false)
	if err != nil || len(events) < 2 {
		t.Fatal(events, err)
	}
	var changes int
	for _, ev := range events {
		if ev.Actor != nil && *ev.Actor == "cleanup" {
			changes++
		}
	}
	if changes != 2 {
		t.Fatal(events)
	}
}
