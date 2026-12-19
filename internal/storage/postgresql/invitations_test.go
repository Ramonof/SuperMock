package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"SuperStub/internal/audit"
	"SuperStub/internal/storage"
	"github.com/lib/pq"
)

func TestInvitationExpiryRevocationAndConcurrentRedemption(t *testing.T) {
	s := auditTestStorage(t, 97)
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
		i, err := s.InviteMember(ctx, 1, address, "organisation_admin", digest)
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
	if _, err := s.InviteMember(ctx, 1, "PRIVATE+test@example.org", "organisation_member", [32]byte{33}); !errors.Is(err, storage.ErrConflict) {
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
