package postgresql

import (
	"database/sql"
	"errors"
	"testing"
)

func TestSAMLProvisioningAndRevocation(t *testing.T) {
	s := auditTestStorage(t, 87)
	ctx := t.Context()
	const issuer = "urn:supermock:saml:https://corp.example"
	const subject = "admin@example.org"
	if _, err := s.db.Exec(`INSERT INTO users(username,password_hash,role) VALUES ('admin@example.org','admin','admin')`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SAMLUser(ctx, issuer, subject, false); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	a, id, err := s.SAMLUser(ctx, issuer, subject, true)
	if err != nil || a.Role != "user" || a.Username == subject || id <= 0 {
		t.Fatal(a, id, err)
	}
	for _, auto := range []bool{false, true} {
		same, link, err := s.SAMLUser(ctx, issuer, subject, auto)
		if err != nil || same.ID != a.ID || link != id {
			t.Fatal(same, link, err)
		}
	}
	if _, err = s.AuthenticateUser(ctx, a.Username, "!"); err == nil {
		t.Fatal("SAML account accepted a password")
	}
	other, _, err := s.SAMLUser(ctx, issuer+"2", subject, true)
	if err != nil || other.ID == a.ID {
		t.Fatal(other, err)
	}
	if err = s.UnlinkOIDC(ctx, a.ID, id); err != nil {
		t.Fatal(err)
	}
	if _, err = s.UserByOIDCLink(ctx, a.ID, id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("stale session", err)
	}
	if _, _, err = s.SAMLUser(ctx, issuer, subject, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("relinked without authorization", err)
	}
	if _, _, err = s.SAMLUser(ctx, "https://oidc.example", subject, true); err == nil {
		t.Fatal("unexpected namespace")
	}
}
