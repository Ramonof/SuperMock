package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"SuperStub/internal/storage"
)

func TestOIDCLinkIdentityIsolationAndRevocation(t *testing.T) {
	s := auditTestStorage(t, 86)
	ctx := context.Background()
	_, err := s.db.Exec(`INSERT INTO users(username,password_hash,role) VALUES ('alice','private','user'),('bob','private','user');
		INSERT INTO role_models(user_id,project_id,role) VALUES(1,1,'write')`)
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "https://login.example.org/tenant"
	a, err := s.LinkOIDC(ctx, 1, issuer, "Alex")
	if err != nil || a.ID < 1 {
		t.Fatal(a, err)
	}
	if same, err := s.LinkOIDC(ctx, 1, issuer, "Alex"); err != nil || same != a {
		t.Fatal(same, err)
	}
	if _, err := s.LinkOIDC(ctx, 2, issuer, "Alex"); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.LinkOIDC(ctx, 1, issuer, "different"); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.LinkOIDC(ctx, 88, issuer, "missing"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	for _, other := range [][2]string{{issuer, "alex"}, {issuer + "/", "Alex"}, {issuer, "alice"}} {
		if _, _, err := s.UserByOIDC(ctx, other[0], other[1]); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(other, err)
		}
	}
	user, id, err := s.UserByOIDC(ctx, issuer, "Alex")
	if err != nil || id != a.ID || user.Username != "alice" || user.PasswordHash != "" || user.Role != "user" {
		t.Fatal(user, id, err)
	}
	if role, err := s.ProjectRole(ctx, user.ID, 1); err != nil || role != "write" {
		t.Fatal(role, err)
	}
	if err := s.UnlinkOIDC(ctx, 2, id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err := s.UnlinkOIDC(ctx, 1, id); err != nil {
		t.Fatal(err)
	}
	b, err := s.LinkOIDC(ctx, 1, issuer, "Alex")
	if err != nil || b.ID == a.ID {
		t.Fatal(b, err)
	}
	if err := s.UnlinkOIDC(ctx, 1, a.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err := s.UserByOIDCLink(ctx, 1, a.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if current, err := s.UserByOIDCLink(ctx, 1, b.ID); err != nil || current != user {
		t.Fatal(current, err)
	}
	if _, err := s.UserByOIDCLink(ctx, 2, b.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err := s.DeleteRegularUser(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OIDCLink(ctx, 1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err := s.LinkOIDC(ctx, 2, issuer, "Alex"); err != nil {
		t.Fatal(err)
	}
}
