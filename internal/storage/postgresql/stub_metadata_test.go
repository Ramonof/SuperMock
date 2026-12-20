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
