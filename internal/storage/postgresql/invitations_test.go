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

func TestInvitationExpiryRevocationAndConcurrentRedemption(t *testing.T) {
	s := auditTestStorage(t, 101)
	ctx, cancel := context.WithTimeout(audit.WithActor(context.Background(), "operator"), 15*time.Second)
	defer cancel()
	if _, err := s.db.Exec(`INSERT INTO users(username,role,password_hash) VALUES('operator','admin',''),('existing','user','')`); err != nil {
		t.Fatal(err)
	}
	second := &Storage{db: journalTestDB(t)}
	var schema string
	if err := s.db.Get(&schema, "SELECT current_schema()"); err != nil {
		t.Fatal(err)
	}
	if _, err := second.db.Exec("SET search_path TO " + pq.QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	const address = "private+test@example.org"
	const password = "long-test-password"
	digest := [32]byte{1}
	issue := func() string {
		t.Helper()
		digest[0]++
		i, err := s.InviteMember(ctx, 1, address, "organisation_admin", models.InvitationAccess{}, digest)
		if err != nil || i.SenderID != 1 || !i.NewUser || i.ExpiresAt.Sub(i.Created) != 7*24*time.Hour {
			t.Fatal(i, err)
		}
		return i.ID
	}
	unavailable := func() {
		t.Helper()
		if _, err := s.AcceptInvitation(ctx, digest, "wrong", password); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
	}
	id := issue()
	if _, err := s.InviteMember(ctx, 1, "PRIVATE+test@example.org", "organisation_member", models.InvitationAccess{}, [32]byte{33}); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	list, n, err := s.PendingInvitations(ctx, "+TEST@", 2, 0)
	if err != nil || n != 1 || len(list) != 1 || list[0].ID != id {
		t.Fatal(list, err)
	}
	if err = s.CancelInvitation(ctx, id); err != nil {
		t.Fatal(err)
	}
	unavailable()
	issue()
	if _, err = s.db.Exec(`UPDATE workspace_invitations SET expires_at=now()-interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	unavailable()
	if _, n, err = s.PendingInvitations(ctx, "", 20, 0); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	issue()
	if _, err = s.AcceptInvitation(ctx, digest, "existing", password); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for name, db := range map[string]*Storage{"alice": s, "bob": second} {
		go func() {
			user, err := db.AcceptInvitation(ctx, digest, name, password)
			if err == nil && user.Role != "admin" {
				err = errors.New("lost invited role")
			}
			results <- err
		}()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, sql.ErrNoRows) || b == nil && errors.Is(a, sql.ErrNoRows)) {
		t.Fatal(a, b)
	}
	var count int
	if err = s.db.Get(&count, `SELECT count(*) FROM users WHERE email_address=$1 AND role='admin'`, address); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if err = s.db.Get(&count, `SELECT count(*) FROM workspace_audit_events WHERE action='INVITE' AND actor='operator' AND entity_name='SuperMock'`); err != nil || count != 3 {
		t.Fatal(count, err)
	}
	issue()
	if _, err = s.db.Exec(`UPDATE users SET role='user' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	unavailable()
}

func TestInvitationAccessAtomicityAndResourceDeletion(t *testing.T) {
	s := auditTestStorage(t, 101)
	ctx := audit.WithActor(context.Background(), "organiser")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.db.Exec(`INSERT INTO users(username,role,password_hash) VALUES('organiser','admin','');
        INSERT INTO teams(name) VALUES('qa');
        INSERT INTO projects(name) VALUES('dummy')`)
	must(err)
	access := models.InvitationAccess{TeamID: 1, TeamRole: "admin", ProjectID: 1, ProjectRole: "read"}
	digest := [32]byte{44}
	issue := func() {
		t.Helper()
		digest[0]++
		inv, err := s.InviteMember(ctx, 1, "invited@example.org", "organisation_member", access, digest)
		must(err)
		if inv.InvitationAccess != access {
			t.Fatal(inv)
		}
		list, total, err := s.PendingInvitations(ctx, "", 20, 0)
		if err != nil || total != 1 || list[0].InvitationAccess != access {
			t.Fatal(list, total, err)
		}
	}
	const pwd = "temporary password"
	issue()
	// Fail the final grant after both the account and team row were inserted.
	_, err = s.db.Exec(`ALTER TABLE role_models ADD CONSTRAINT reject_grants CHECK (false) NOT VALID`)
	must(err)
	if _, err = s.AcceptInvitation(ctx, digest, "recipient", pwd); err == nil {
		t.Fatal("partial grant succeeded")
	}
	var n int
	must(s.db.Get(&n, `SELECT count(*) FROM users WHERE username='recipient'`))
	if n != 0 {
		t.Fatal("account survived rollback")
	}
	_, err = s.db.Exec("ALTER TABLE role_models DROP CONSTRAINT reject_grants")
	must(err)
	u, err := s.AcceptInvitation(ctx, digest, "recipient", pwd)
	must(err)
	if u.Role != "user" {
		t.Fatal(u.Role)
	}
	if role, err := s.ProjectRole(ctx, u.ID, 1); err != nil || role != "read" {
		t.Fatal(role, err)
	}
	roster, err := s.TeamRoster(ctx, 1)
	if err != nil || len(roster) != 1 || roster[0].ID != u.ID || roster[0].Permission != "team_admin" {
		t.Fatal(roster, err)
	}
	must(s.db.Get(&n, `SELECT count(*) FROM audit_grant_details d JOIN workspace_audit_events e ON e.id=d.event_id
        WHERE d.subject_name='recipient' AND e.actor='organiser' AND e.action='ACL_GRANT'`))
	if n != 2 {
		t.Fatal("missing grants", n)
	}
	for _, query := range []string{`DELETE FROM teams WHERE id=1`, `DELETE FROM projects WHERE name='dummy'`} {
		issue()
		_, err = s.db.Exec(query)
		must(err)
		if _, err = s.AcceptInvitation(ctx, digest, "unexpected", pwd); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("deleted resource accepted", err)
		}
		if _, err = s.InviteMember(ctx, 1, "invalid@example.org", "organisation_member", access, digest); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("missing resource", err)
		}
		access = models.InvitationAccess{ProjectID: 2, ProjectRole: "write"}
	}
}
