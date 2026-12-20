package postgresql

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/openapigit"
	"SuperStub/internal/storage"
)

func TestGitSyncGuardsBothRevisionsAndRollsBackGeneration(t *testing.T) {
	s := auditTestStorage(t, 110)
	ctx := context.Background()
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	git, err := s.SaveOpenAPIGit(ctx, 1, openapigit.Config{Repository: "git@example.org:org/api.git", Branch: "main", File: "api.yaml"}, "")
	if err != nil {
		t.Fatal(err)
	}
	read := func() openapigit.Settings {
		t.Helper()
		result, err := s.OpenAPIGit(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	contract := models.OpenAPIContract{Mode: "soft", Document: "original"}
	on := true
	generation := models.OpenAPIStubGeneration{Enabled: &on, GenerateDefaults: &on, Build: func(defaults bool) ([]models.RestStub, error) {
		if !defaults {
			t.Fatal("fallback setting lost")
		}
		return nil, nil
	}}
	if err = s.PutOpenAPIContract(ctx, 1, contract, nil, generation); err != nil {
		t.Fatal(err)
	}
	current, err := s.OpenAPIContract(ctx, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	contract = current
	contract.Document = "remote"
	rejected := errors.New("generation failed")
	bad := models.OpenAPIStubGeneration{Build: func(bool) ([]models.RestStub, error) { return nil, rejected }}
	if err = s.SyncOpenAPIGit(ctx, 1, git.Revision, "new", contract, bad, nil); !errors.Is(err, rejected) {
		t.Fatal(err)
	}
	saved, err := s.OpenAPIContract(ctx, 1, 0)
	if err != nil || saved != current || read().SyncedDigest != "" || read().Revision != git.Revision {
		t.Fatal("partial pull", err)
	}
	key := "new-key"
	good := models.OpenAPIStubGeneration{Build: func(defaults bool) ([]models.RestStub, error) {
		if !defaults {
			t.Fatal("fallback setting lost on pull")
		}
		return []models.RestStub{{Name: "generated", OpenAPISourceKey: &key, Path: "/new", ProjectId: 1, Method: "GET", Type: "text", ResponseStatus: 200, ResponseBody: "ok", QueryParams: "{}"}}, nil
	}}
	if err = s.SyncOpenAPIGit(ctx, 1, git.Revision, "new", contract, good, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Stubs(ctx, "1")
	if err != nil || len(rows) != 1 || rows[0].Name != "generated" {
		t.Fatal(rows, err)
	}
	saved, err = s.OpenAPIContract(ctx, 1, 0)
	if err != nil || saved.Document != "remote" || !saved.GenerateDefaults || saved.Mode != "soft" {
		t.Fatal(saved, err)
	}
	updated := read()
	if updated.SyncedDigest != "new" || updated.Revision == git.Revision {
		t.Fatal("sync point missing")
	}
	calls := 0
	push := func(context.Context) error { calls++; return rejected }
	if err = s.SyncOpenAPIGit(ctx, 1, updated.Revision, "stale", current, good, push); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("stale contract", err)
	}
	if err = s.SyncOpenAPIGit(ctx, 1, git.Revision, "stale", saved, good, push); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("stale settings", err)
	}
	if calls != 0 {
		t.Fatal("pushed stale document")
	}
	if err = s.SyncOpenAPIGit(ctx, 1, updated.Revision, "failed", saved, good, push); !errors.Is(err, rejected) || calls != 1 || read().SyncedDigest != "new" {
		t.Fatal("recorded failed push", err)
	}
}
