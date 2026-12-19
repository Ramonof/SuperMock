package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"SuperStub/internal/storage"
)

func TestDeleteRegularUserRevokesPersonalGrantsWithoutDeletingResources(t *testing.T) {
	s := auditTestStorage(t, 84)
	ctx := context.Background()
	run := func(q string) {
		t.Helper()
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	run(`INSERT INTO users(id,username,role,password_hash) VALUES (41,'owner','admin',''), (42,'old','user',''), (43,'peer','user','');
		INSERT INTO role_models(user_id,project_id,role) VALUES (41,1,'admin'), (42,1,'admin'), (43,1,'read');
		INSERT INTO teams(name) VALUES('staff');
		INSERT INTO team_members(team_id,user_id) VALUES(1,42),(1,43);
		INSERT INTO project_csv_sources(project_id,name,contents,columns,row_count) VALUES(1,'stock','sku',ARRAY['sku'],0);
		INSERT INTO source_roles(source_id,user_id,role) VALUES(1,42,'viewer'),(1,43,'editor');
		INSERT INTO git_ssh_keys(id,name,repository,public_key,key_envelope) VALUES('00000000-0000-0000-0000-000000000001','deploy','repo','public','data');
		INSERT INTO git_key_access(key_id,user_id) SELECT id,42 FROM git_ssh_keys;
		INSERT INTO git_key_access(key_id,team_id) SELECT id,1 FROM git_ssh_keys;
		CREATE TABLE hold_account(user_id int REFERENCES users(id));
		INSERT INTO hold_account VALUES(42)`)
	if err := s.DeleteRegularUser(ctx, 41); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if err := s.DeleteRegularUser(ctx, 42); err == nil {
		t.Fatal("expected FK failure")
	}
	var n int
	if err := s.db.Get(&n, "SELECT count(*) FROM role_models"); err != nil || n != 3 {
		t.Fatal("memberships not rolled back", n, err)
	}
	run("DROP TABLE hold_account")
	if err := s.DeleteRegularUser(ctx, 42); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRegularUser(ctx, 42); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err := s.UserByID(ctx, 42); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	for table, want := range map[string]int{"users": 2, "role_models": 2, "team_members": 1, "source_roles": 1, "git_key_access": 1,
		"git_ssh_keys": 1, "projects": 1, "teams": 1, "project_csv_sources": 1} {
		if err := s.db.Get(&n, "SELECT count(*) FROM "+table); err != nil || n != want {
			t.Fatal(table, n, want, err)
		}
	}
	if err := s.db.Get(&n, "SELECT count(*) FROM effective_git_key_access WHERE user_id=43"); err != nil || n != 1 {
		t.Fatal("peer lost team grant", n, err)
	}
}
