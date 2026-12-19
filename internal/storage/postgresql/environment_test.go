package postgresql

import (
	"context"
	"errors"
	"testing"

	"SuperStub/internal/storage"
)

func TestEnvironmentTransactionAndOwnership(t *testing.T) {
	s := auditTestStorage(t, 79)
	ctx := context.Background()
	if _, err := s.db.Exec(`INSERT INTO users(username,password_hash,role) VALUES ('author','','user'),('other','','user')`); err != nil {
		t.Fatal(err)
	}
	ids, err := s.CreateEnvironment(ctx, map[string]string{"a": "Orders [stage]", "b": "Billing [stage]"}, 1)
	if err != nil || len(ids) != 2 || ids["a"] == ids["b"] {
		t.Fatal(ids, err)
	}
	for key, name := range map[string]string{"a": "Orders [stage]", "b": "Billing [stage]"} {
		id := ids[key]
		got, err := s.GetByIdProject(ctx, id)
		if err != nil || got.Name != name {
			t.Fatal(got, err)
		}
		if role, err := s.ProjectRole(ctx, 1, id); err != nil || role != "admin" {
			t.Fatal(role, err)
		}
		if role, err := s.ProjectRole(ctx, 2, id); err != nil || role != "" {
			t.Fatal(role, err)
		}
	}
	if _, err := s.CreateEnvironment(ctx, map[string]string{"a": "Alpha [stage]", "b": "Orders [stage]"}, 2); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.CreateEnvironment(ctx, map[string]string{"new": "Beta [stage]"}, 99999); err == nil {
		t.Fatal("missing owner accepted")
	}
	var count int
	if err := s.db.Get(&count, `SELECT count(*) FROM projects WHERE name IN ('Alpha [stage]','Beta [stage]')`); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	ids, err = s.CreateEnvironment(ctx, map[string]string{"new": "Beta [stage]"}, 0)
	if err != nil || ids["new"] <= 0 {
		t.Fatal(ids, err)
	}
	if err := s.db.Get(&count, `SELECT count(*) FROM role_models WHERE project_id=$1`, ids["new"]); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
