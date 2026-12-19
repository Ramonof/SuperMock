package postgresql

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"testing"

	"SuperStub/internal/openapigit"
	"SuperStub/internal/storage"
)

func TestProjectGitSettingsLifecycle(t *testing.T) {
	s := auditTestStorage(t, 81)
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	ctx := context.Background()
	c := openapigit.Config{Repository: "git@example.org:org/api.git", Branch: "main", File: "openapi.yaml"}
	first, err := s.SaveOpenAPIGit(ctx, 1, c, "")
	if err != nil || first.Revision == "" || first.PublicKey == "" || len(first.Envelope) == 0 {
		t.Fatal(err)
	}
	if _, err = s.OpenAPIGit(ctx, 2); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("other project", err)
	}
	if _, err = s.SaveOpenAPIGit(ctx, 1, c, ""); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("second create", err)
	}
	if _, err = s.db.Exec("UPDATE project_openapi_git SET synced_digest='synced'"); err != nil {
		t.Fatal(err)
	}
	same, err := s.SaveOpenAPIGit(ctx, 1, c, first.Revision)
	if err != nil || same.SyncedDigest != "synced" || same.Revision == first.Revision {
		t.Fatal(err)
	}
	c.Branch = "feature/api"
	changed, err := s.SaveOpenAPIGit(ctx, 1, c, same.Revision)
	if err != nil || changed.PublicKey != first.PublicKey || changed.SyncedDigest != "" {
		t.Fatal(err)
	}
	c.Repository = "git@example.org:org/other.git"
	rotated, err := s.SaveOpenAPIGit(ctx, 1, c, changed.Revision)
	if err != nil || rotated.PublicKey == first.PublicKey {
		t.Fatal(err)
	}
	if err = s.DeleteOpenAPIGit(ctx, 1, first.Revision); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("stale delete", err)
	}
	if err = s.DeleteOpenAPIGit(ctx, 1, rotated.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = s.OpenAPIGit(ctx, 1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}
