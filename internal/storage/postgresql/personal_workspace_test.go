package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/lib/pq"
)

func TestPersonalWorkspace(t *testing.T) {
	s := auditTestStorage(t, 113)
	ctx := audit.WithActor(context.Background(), "manager")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := s.db.ExecContext(ctx, query, args...)
		must(err)
	}
	check := func(query string, args ...any) {
		t.Helper()
		var ok bool
		must(s.db.GetContext(ctx, &ok, query, args...))
		if !ok {
			t.Fatal(query)
		}
	}
	var root string
	must(s.db.Get(&root, "SELECT current_schema()"))
	const password = "Personal test password 37"
	manager, err := s.CreateUser(ctx, "manager", password, "admin")
	must(err)
	member, err := s.CreateUser(ctx, "member", password, "user")
	must(err)
	id := member.ID
	exec(`UPDATE users SET email_address='test@example.org',marketing_opt_in=true,share_directory_email=true WHERE id=$1`, id)
	exec(`INSERT INTO oidc_links(user_id,issuer,subject) VALUES($1,'issuer','account')`, id)
	exec(`INSERT INTO mock_hostnames VALUES(1,'team')`)
	must(s.AddProjectMember(ctx, 1, id))
	_, err = s.RotateAPIToken(ctx, id, 0, 0, [32]byte{1})
	must(err)
	if err = s.RemoveOrganisationMember(ctx, id, id); !errors.Is(err, storage.ErrNotWorkspaceAdmin) {
		t.Fatal(err)
	}
	if err = s.RemoveOrganisationMember(ctx, manager.ID, manager.ID); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if err = s.RemoveOrganisationMember(ctx, manager.ID, 999); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}

	exec(`CREATE FUNCTION cancel_removal() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'stop'; END $$;
        CREATE TRIGGER cancel BEFORE DELETE ON users FOR EACH ROW EXECUTE FUNCTION cancel_removal()`)
	var pg *pq.Error
	if err = s.RemoveOrganisationMember(ctx, manager.ID, id); !errors.As(err, &pg) || pg.Message != "stop" {
		t.Fatalf("forced rollback: %v", err)
	}
	check(`SELECT personal_schema IS NULL FROM workspace_accounts WHERE user_id=$1`, id)
	check(`SELECT count(*)=1 FROM role_models WHERE user_id=$1`, id)
	_, err = s.APITokenOwner(ctx, [32]byte{1})
	must(err)
	exec(`DROP TRIGGER cancel ON users`)
	must(s.RemoveOrganisationMember(ctx, manager.ID, id))
	schema, err := s.WorkspaceForAccount(ctx, id)
	must(err)
	if schema == "" || schema == root {
		t.Fatal(schema)
	}
	t.Cleanup(func() {
		exec("SET search_path TO " + pq.QuoteIdentifier(root) + "; DROP SCHEMA " + pq.QuoteIdentifier(schema) + " CASCADE")
	})
	for _, table := range []string{"role_models", "user_api_tokens", "oidc_links"} {
		check("SELECT count(*)=0 FROM "+table+" WHERE user_id=$1", id)
	}
	if _, err = s.UserByID(ctx, id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err = s.CreateUser(ctx, "member", password, "user"); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	check(`SELECT count(*)=1 FROM projects WHERE name='demo'`)
	exec("SET search_path TO " + pq.QuoteIdentifier(schema))
	user, err := s.AuthenticateUser(ctx, "member", password)
	must(err)
	if user.ID != id || user.Role != "user" {
		t.Fatal(user)
	}
	check(`SELECT email_address='test@example.org' AND marketing_opt_in AND NOT share_directory_email FROM users`)
	check(`SELECT count(*)=0 FROM workspace_audit_events WHERE actor='manager'`)
	check(`SELECT count(*)=0 FROM projects`)
	check(`SELECT count(*)=0 FROM oidc_links`)
	if _, err = s.CreateMockAPI(ctx, models.MockAPI{Name: "demo", Hostname: "team"}, id); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	api, err := s.CreateMockAPI(ctx, models.MockAPI{Name: "demo", Hostname: "mine"}, id)
	must(err)
	if api.ID == 1 {
		t.Fatal("reused public project ID")
	}
	token, err := s.RotateAPIToken(ctx, id, 0, 0, [32]byte{2})
	must(err)
	exec("SET search_path TO " + pq.QuoteIdentifier(root))
	check(`SELECT count(*)=1 FROM personal_token_routes WHERE user_id=$1`, id)
	check(`SELECT project_id=$1 FROM workspace_project_routes WHERE hostname='mine'`, api.ID)
	if got, err := s.WorkspaceForProject(ctx, api.ID); err != nil || got != schema {
		t.Fatal(got, err)
	}
	if got, err := s.WorkspaceForProject(ctx, 1); err != nil || got != "" {
		t.Fatal(got, err)
	}
	if _, err = s.CreateMockAPI(ctx, models.MockAPI{Name: "other", Hostname: "mine"}, manager.ID); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	directory := s.EnableWorkspaces(os.Getenv("SUPERMOCK_TEST_DATABASE_URL"))
	t.Cleanup(directory.close)
	if _, err = s.PersonalWorkspace(ctx, "public"); err == nil {
		t.Fatal("accepted primary schema")
	}
	if _, err = s.PersonalWorkspace(ctx, "sm_personal_00000000000000000000000000000000"); err == nil {
		t.Fatal("missing schema fell back to primary")
	}
	logged, err := directory.AuthenticateUser(ctx, "member", password)
	must(err)
	if logged.ID != id || logged.Workspace != schema {
		t.Fatal(logged)
	}
	if _, err = directory.AuthenticateUser(ctx, "member", "invalid"); err == nil {
		t.Fatal("incorrect password accepted")
	}
	primary, err := directory.UserByID(ctx, manager.ID)
	must(err)
	if primary.Workspace != "" {
		t.Fatal(primary)
	}
	child, err := s.ProjectWorkspace(ctx, api.ID)
	must(err)
	if _, err = child.UserByID(ctx, manager.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err = child.MockAPI(ctx, 1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	must(directory.RecordLogin(ctx, id, "member"))
	check(`SELECT count(*)=0 FROM workspace_audit_events WHERE action='LOGIN'`)
	check(`SELECT count(*)=1 FROM ` + pq.QuoteIdentifier(schema) + `.workspace_audit_events WHERE action='LOGIN'`)
	owner, err := directory.APITokenOwner(ctx, [32]byte{2})
	must(err)
	if owner.Workspace != schema || owner.ID != id {
		t.Fatal(owner)
	}
	rotated, err := child.RotateAPIToken(ctx, id, 0, token.ID, [32]byte{3})
	must(err)
	if _, err = directory.APITokenOwner(ctx, [32]byte{2}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	must(child.RevokeAPIToken(ctx, id, rotated.ID))
	check(`SELECT count(*)=0 FROM personal_token_routes`)
}
