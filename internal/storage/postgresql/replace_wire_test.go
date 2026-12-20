package postgresql

import (
	"context"
	"errors"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestReplaceWireMappingsTransaction(t *testing.T) {
	s := auditTestStorage(t, 110)
	ctx := audit.WithActor(context.Background(), "publisher")
	makeStub := func(name, path string) models.RestStub {
		return models.RestStub{ProjectId: 1, Name: name, Path: path, Method: "GET", Type: "text", ResponseBody: "ok", ResponseStatus: 200, ResponseSequence: "[]", QueryParams: "{}"}
	}
	a, b := makeStub("a", "/a"), makeStub("b", "/b")
	if err := s.SaveStubs(ctx, []models.RestStub{a, b, makeStub("old", "/old")}); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]models.RestStub {
		t.Helper()
		rows, err := s.Stubs(ctx, "1")
		if err != nil {
			t.Fatal(err)
		}
		result := map[string]models.RestStub{}
		for _, row := range rows {
			result[row.Name] = row
		}
		return result
	}
	before := read()
	stale := errors.New("version changed")
	if _, err := s.ReplaceWireMappings(ctx, 1, nil, func(rows []models.RestStub) error {
		if len(rows) != 3 {
			t.Fatal(rows)
		}
		return stale
	}); !errors.Is(err, stale) {
		t.Fatal(err)
	}
	ok := func([]models.RestStub) error { return nil }
	if _, err := s.ReplaceWireMappings(ctx, 1, []models.RestStub{a, makeStub("second", "/a")}, ok); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if got := read(); len(got) != 3 || got["old"].ID != before["old"].ID {
		t.Fatal("deferred conflict did not roll back", got)
	}
	if _, err := s.db.Exec("INSERT INTO projects(name) VALUES ('other')"); err != nil {
		t.Fatal(err)
	}
	other := makeStub("a", "/a")
	other.ProjectId = 2
	if _, err := s.SaveStub(ctx, other); err != nil {
		t.Fatal(err)
	}
	a.Path, b.Path = b.Path, a.Path
	a.ResponseBody = "new"
	if _, err := s.ReplaceWireMappings(ctx, 1, []models.RestStub{a, b, makeStub("c", "/c")}, ok); err != nil {
		t.Fatal(err)
	}
	got := read()
	if len(got) != 3 || got["a"].ID != before["a"].ID || got["b"].ID != before["b"].ID || got["a"].Path != "/b" || got["a"].ResponseBody != "new" || got["c"].ID == 0 || got["old"].ID != 0 {
		t.Fatal(got)
	}
	if rows, err := s.Stubs(ctx, "2"); err != nil || len(rows) != 1 || rows[0].ResponseBody != "ok" {
		t.Fatal(rows, err)
	}
	events, err := s.ProjectAuditEvents(ctx, 1, 0, 50, false)
	if err != nil || len(events) != 7 || events[0].Actor == nil || *events[0].Actor != "publisher" {
		t.Fatal(events, err)
	}
	if _, err := s.ReplaceWireMappings(ctx, 99, nil, ok); !errors.Is(err, storage.ErrAppNotFound) {
		t.Fatal(err)
	}
	enabled := true
	if err := s.PutOpenAPIContract(ctx, 1, models.OpenAPIContract{Document: "{}", Mode: "soft"}, nil, models.OpenAPIStubGeneration{GenerateDocument: &enabled}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReplaceWireMappings(ctx, 1, nil, ok); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("managed project", err)
	}
}
