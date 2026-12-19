package postgresql

import (
	"context"
	"errors"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestWireProjectCreationRollsBackAllDependencies(t *testing.T) {
	s := auditTestStorage(t, 79)
	ctx := audit.WithActor(context.Background(), "publisher")
	if _, err := s.db.Exec("INSERT INTO users(username,password_hash,role) VALUES('publisher','','user')"); err != nil {
		t.Fatal(err)
	}
	valid := models.RestStub{ProjectId: 1, Name: "hello", Type: "text", Method: "GET", Path: "/hello", ResponseBody: "world", ResponseStatus: 200, ResponseSequence: "[]", QueryParams: "{}"}
	bad := valid
	limit := "missing"
	bad.Name, bad.Path, bad.RateLimitName = "other", "/other", &limit
	if id, saved, err := s.CreateWireProject(ctx, "Example", 1, []models.RestStub{valid, bad}); !errors.Is(err, models.ErrUnknownRateLimit) || id != 0 || saved != nil {
		t.Fatal(err, id)
	}
	var count int
	if err := s.db.Get(&count, "SELECT count(*) FROM role_models"); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	id, saved, err := s.CreateWireProject(ctx, "Example", 1, []models.RestStub{valid})
	if err != nil || id <= 1 {
		t.Fatal(id, err)
	}
	if len(saved) != 1 || saved[0].ID <= 0 || saved[0].ProjectId != id || saved[0].Name != "hello" || saved[0].Priority == nil {
		t.Fatalf("missing normalized snapshot: %+v", saved)
	}
	if role, err := s.ProjectRole(ctx, 1, id); err != nil || role != "admin" {
		t.Fatal(role, err)
	}
	if err := s.db.Get(&count, "SELECT count(*) FROM reststubs WHERE project_id=$1 AND name='hello'", id); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if _, _, err := s.CreateWireProject(ctx, "Example", 1, nil); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	events, err := s.ProjectAuditEvents(ctx, id, 0, 50, false)
	if err != nil || len(events) != 1 || events[0].Actor == nil || *events[0].Actor != "publisher" {
		t.Fatal(events, err)
	}
}
