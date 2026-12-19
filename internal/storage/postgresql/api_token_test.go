package postgresql

import (
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestPersonalTokenFollowsRoleAndOriginalLogin(t *testing.T) {
	s := auditTestStorage(t, 88)
	ctx := context.Background()
	if _, err := s.db.Exec(`INSERT INTO users(username,password_hash,role) VALUES('alice','private','user'),('bob','private','user')`); err != nil {
		t.Fatal(err)
	}
	link, err := s.LinkOIDC(ctx, 1, "https://id.example", "one")
	if err != nil {
		t.Fatal(err)
	}
	secret, hash, err := utils.NewAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RotateAPIToken(ctx, 2, link.ID, 0, hash); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	first, err := s.RotateAPIToken(ctx, 1, link.ID, 0, hash)
	if err != nil || !first.Linked {
		t.Fatal(first, err)
	}
	var stored []byte
	if err := s.db.Get(&stored, "SELECT token_hash FROM user_api_tokens"); err != nil || len(stored) != 32 || string(stored) == secret {
		t.Fatal("invalid digest", err)
	}
	if _, err := s.db.Exec("UPDATE users SET role='admin' WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	owner, err := s.APITokenOwner(ctx, hash)
	if err != nil || owner.Role != "admin" || owner.TokenID != first.ID || owner.LinkID != link.ID || owner.PasswordHash != "" {
		t.Fatal(owner, err)
	}
	_, nextHash, err := utils.NewAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.RotateAPIToken(ctx, 1, 0, first.ID, nextHash)
	if err != nil || next.ID == first.ID || !next.Linked {
		t.Fatal(next, err)
	}
	if _, err := s.RotateAPIToken(ctx, 1, 0, first.ID, hash); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("stale rotation", err)
	}
	if _, err := s.APITokenOwner(ctx, hash); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err := s.RevokeAPIToken(ctx, 1, first.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if status, err := s.APITokenStatus(ctx, 1); err != nil || status != next {
		t.Fatal(status, err)
	}
	if _, err := s.RotateAPIToken(ctx, 2, 0, 0, hash); err != nil {
		t.Fatal(err)
	}
	if err := s.UnlinkOIDC(ctx, 1, link.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.APITokenOwner(ctx, nextHash); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("unlinked token still live", err)
	}
	if _, err := s.RotateAPIToken(ctx, 1, link.ID, 0, nextHash); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("stale SSO grant", err)
	}
	if _, err := s.APITokenOwner(ctx, hash); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRegularUser(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.APITokenOwner(ctx, hash); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}
