package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/lib/pq"
)

func TestWorkspaceRoleTransferAndBootstrap(t *testing.T) {
	s := auditTestStorage(t, 101)
	ctx, cancel := context.WithTimeout(audit.WithActor(context.Background(), "operator"), 15*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const password = "local account test 42"
	must(s.BootstrapAdmin(ctx, "operator", password))
	admin, err := s.AuthenticateUser(ctx, "operator", password)
	must(err)
	peer, err := s.CreateUser(ctx, "peer", password, "user")
	must(err)
	if err = s.SetWorkspaceRole(ctx, admin.ID, admin.ID, "user"); !errors.Is(err, storage.ErrLastWorkspaceAdmin) {
		t.Fatal(err)
	}
	if err = s.SetWorkspaceRole(ctx, peer.ID, peer.ID, "admin"); !errors.Is(err, storage.ErrNotWorkspaceAdmin) {
		t.Fatal(err)
	}
	if err = s.SetWorkspaceRole(ctx, admin.ID, 999, "admin"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	digest := [32]byte{42}
	_, err = s.InviteMember(ctx, admin.ID, "test@example.org", "organisation_admin", models.InvitationAccess{}, digest)
	must(err)
	_, err = s.RotateAPIToken(ctx, admin.ID, 0, 0, digest)
	must(err)
	must(s.SetWorkspaceRole(ctx, admin.ID, peer.ID, "admin"))
	must(s.SetWorkspaceRole(ctx, admin.ID, peer.ID, "admin"))
	must(s.SetWorkspaceRole(ctx, admin.ID, admin.ID, "user"))
	must(s.BootstrapAdmin(ctx, "operator", "new password for testing"))
	owner, err := s.APITokenOwner(ctx, digest)
	if err != nil || owner.Role != "user" {
		t.Fatal(owner.Role, err)
	}
	if _, err = s.InviteMember(ctx, admin.ID, "test@example.org", "organisation_admin", models.InvitationAccess{}, digest); !errors.Is(err, storage.ErrNotWorkspaceAdmin) {
		t.Fatal(err)
	}
	var perms []string
	must(s.db.Select(&perms, `SELECT e.actor || '/' || d.subject_name || '/' || e.action || '/' || d.permission
        FROM workspace_audit_events e JOIN audit_grant_details d ON d.event_id=e.id
        WHERE e.entity_type='ORGANISATION' ORDER BY e.id`))
	if len(perms) != 4 || perms[0] != "operator/peer/ACL_REVOKE/organisation_member" || perms[1] != "operator/peer/ACL_GRANT/organisation_admin" ||
		perms[2] != "operator/operator/ACL_REVOKE/organisation_admin" || perms[3] != "operator/operator/ACL_GRANT/organisation_member" {
		t.Fatal(perms)
	}
	must(s.SetWorkspaceRole(ctx, peer.ID, admin.ID, "admin"))
	if _, err = s.AcceptInvitation(ctx, digest, "newuser", password); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("invitation revived", err)
	}
	must(s.SetWorkspaceRole(ctx, peer.ID, admin.ID, "user"))
	must(s.DeleteRegularUser(ctx, admin.ID))
	must(s.BootstrapAdmin(ctx, "operator", password))
	if _, err = s.AuthenticateUser(ctx, "operator", password); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("removed account recreated", err)
	}
}

func TestWorkspaceRoleConcurrentSelfDemotions(t *testing.T) {
	s := auditTestStorage(t, 101)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := s.db.Exec(`INSERT INTO users(id,username,role,password_hash) VALUES (81,'a','admin',''),(82,'b','admin','')`); err != nil {
		t.Fatal(err)
	}
	other := &Storage{db: journalTestDB(t)}
	var schema string
	if err := s.db.Get(&schema, "SELECT current_schema()"); err != nil {
		t.Fatal(err)
	}
	if _, err := other.db.Exec("SET search_path TO " + pq.QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for id, db := range map[int]*Storage{81: s, 82: other} {
		go func() { <-start; results <- db.SetWorkspaceRole(ctx, id, id, "user") }()
	}
	close(start)
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, storage.ErrLastWorkspaceAdmin) || b == nil && errors.Is(a, storage.ErrLastWorkspaceAdmin)) {
		t.Fatal(a, b)
	}
	var n int
	if err := s.db.Get(&n, `SELECT count(*) FROM users WHERE role='admin'`); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
