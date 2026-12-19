package postgresql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"testing"

	"SuperStub/internal/storage"
)

func TestGitKeyDirectory(t *testing.T) {
	s := auditTestStorage(t, 82)
	ctx := context.Background()
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	const repo = "git@example.org:team/api.git"
	a, err := s.CreateGitKey(ctx, "API_1", repo)
	if err != nil || !strings.HasPrefix(a.PublicKey, "ssh-ed25519 ") {
		t.Fatal(err)
	}
	var sealed []byte
	if err = s.db.Get(&sealed, "SELECT key_envelope FROM git_ssh_keys WHERE id=$1", a.ID); err != nil || len(sealed) == 0 || bytes.Contains(sealed, []byte("PRIVATE KEY")) {
		t.Fatal("private key must be sealed", err)
	}
	if _, err = s.CreateGitKey(ctx, "api_1", repo); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("duplicate", err)
	}
	b, err := s.CreateGitKey(ctx, "API%2", repo)
	if err != nil || b.PublicKey == a.PublicKey {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		q             string
		offset, total int
		id            string
	}{
		{"api", 0, 2, b.ID}, {"API", 1, 2, a.ID}, {"%", 0, 1, b.ID}, {"_", 0, 1, a.ID}, {"api", 2, 2, ""},
	} {
		keys, total, err := s.GitKeys(ctx, 0, true, tc.q, 1, tc.offset)
		if err != nil || total != tc.total || keys == nil || (tc.id == "" && len(keys) != 0) || (tc.id != "" && (len(keys) != 1 || keys[0].ID != tc.id)) {
			t.Fatal(tc, keys, total, err)
		}
	}
	if _, err = s.RenameGitKey(ctx, a.ID, b.Name); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	renamed, err := s.RenameGitKey(ctx, a.ID, "New")
	a.Name = "New"
	if err != nil || renamed != a {
		t.Fatal(renamed, err)
	}
	if err = s.DeleteGitKey(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteGitKey(ctx, a.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	access, err := os.ReadFile("../../../migrations/82_git_key_access.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(string(access)); err != nil {
		t.Fatal(err)
	}
	binding, err := os.ReadFile("../../../migrations/81_project_git_key.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(string(binding)); err != nil {
		t.Fatal(err)
	}
	down, err := os.ReadFile("../../../migrations/80_git_ssh_keys.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(string(down)); err != nil {
		t.Fatal(err)
	}
}
