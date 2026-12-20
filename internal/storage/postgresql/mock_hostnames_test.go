package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestMockHostnameOwnershipAndRollback(t *testing.T) {
	s := auditTestStorage(t, 113)
	ctx := audit.WithActor(context.Background(), "author")
	if _, err := s.db.Exec(`INSERT INTO users(id,username,password_hash,role) VALUES(7,'author','','user')`); err != nil {
		t.Fatal(err)
	}
	api, err := s.CreateMockAPI(ctx, models.MockAPI{Name: "Orders", Hostname: "orders"}, 7)
	if err != nil || api.ID <= 1 {
		t.Fatal(api, err)
	}
	if got, err := s.MockAPI(ctx, api.ID); err != nil || got != api {
		t.Fatal(got, err)
	}
	if role, err := s.ProjectRole(ctx, 7, api.ID); err != nil || role != "admin" {
		t.Fatal(role, err)
	}
	if _, err := s.CreateMockAPI(ctx, models.MockAPI{Name: "Other", Hostname: "orders"}, 7); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.CreateMockAPI(ctx, models.MockAPI{Name: "Orders", Hostname: "other"}, 7); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.CreateMockAPI(ctx, models.MockAPI{Name: "Invalid", Hostname: "bad.host"}, 7); err == nil {
		t.Fatal("database accepted invalid host label")
	}
	for _, q := range []string{
		"SELECT count(*) FROM projects WHERE name <> 'demo'",
		"SELECT count(*) FROM role_models WHERE user_id=7",
		"SELECT count(*) FROM mock_hostnames",
		"SELECT count(*) FROM workspace_audit_events WHERE entity_type='MOCK_API' AND actor='author' AND action='CREATE'",
		"SELECT count(*) FROM workspace_audit_events WHERE entity_type='MOCK_API' AND actor='author' AND action='ACL_GRANT'",
	} {
		var count int
		if err := s.db.Get(&count, q); err != nil || count != 1 {
			t.Fatal(q, count, err)
		}
	}
	if id, err := s.MockProjectID(ctx, "orders"); err != nil || id != api.ID {
		t.Fatal(id, err)
	}
	if err := s.DeleteMockAPI(ctx, 7, api.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MockProjectID(ctx, "orders"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err := s.CreateMockAPI(ctx, models.MockAPI{Name: "Other", Hostname: "orders"}, 7); err != nil {
		t.Fatal(err)
	}
	if legacy, err := s.MockAPI(ctx, 1); err != nil || legacy.Hostname != "" || legacy.Name != "demo" {
		t.Fatal(legacy, err)
	}
}
