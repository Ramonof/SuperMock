package postgresql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"os"
	"testing"

	"SuperStub/internal/openapigit"
	"SuperStub/internal/storage"
)

func TestProjectGitKeyBinding(t *testing.T) {
	s := auditTestStorage(t, 81)
	ctx := context.Background()
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if _, err := s.db.Exec("INSERT INTO projects(name) VALUES ('other')"); err != nil {
		t.Fatal(err)
	}
	const repo = "git@example.org:team/api.git"
	key, err := s.CreateGitKey(ctx, "Team", repo)
	if err != nil {
		t.Fatal(err)
	}
	c := openapigit.Config{KeyID: key.ID, Repository: repo, Branch: "main", File: "api.yaml"}
	one, err := s.SaveOpenAPIGit(ctx, 1, c, "")
	if err != nil || one.KeyID != key.ID || one.PublicKey != key.PublicKey || len(one.Envelope) == 0 {
		t.Fatal(err)
	}
	two, err := s.SaveOpenAPIGit(ctx, 2, c, "")
	if err != nil || !bytes.Equal(one.Envelope, two.Envelope) {
		t.Fatal(err)
	}
	var copies int
	if err = s.db.Get(&copies, "SELECT count(*) FROM project_openapi_git WHERE key_envelope IS NOT NULL OR public_key IS NOT NULL"); err != nil || copies != 0 {
		t.Fatal(copies, err)
	}
	if err = s.DeleteGitKey(ctx, key.ID); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("deleted a bound key", err)
	}
	wrong := c
	wrong.Repository += "2"
	if _, err = s.SaveOpenAPIGit(ctx, 1, wrong, one.Revision); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("wrong repository", err)
	}
	if _, err = s.db.Exec("UPDATE project_openapi_git SET synced_digest='old'"); err != nil {
		t.Fatal(err)
	}
	same, err := s.SaveOpenAPIGit(ctx, 1, c, one.Revision)
	if err != nil || same.SyncedDigest != "old" {
		t.Fatal(err)
	}
	c.KeyID = ""
	private, err := s.SaveOpenAPIGit(ctx, 1, c, same.Revision)
	if err != nil || private.KeyID != "" || private.PublicKey == one.PublicKey || private.SyncedDigest != "" {
		t.Fatal(err)
	}
	if err = s.DeleteGitKey(ctx, key.ID); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	down, err := os.ReadFile("../../../migrations/81_project_git_key.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(string(down)); err != nil {
		t.Fatal(err)
	}
	var id int
	if err = s.db.Get(&id, "SELECT project_id FROM project_openapi_git WHERE project_id=2"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err = s.db.Get(&id, "SELECT project_id FROM project_openapi_git WHERE project_id=1"); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteGitKey(ctx, key.ID); err != nil {
		t.Fatal(err)
	}
}
