package postgresql

import (
	"context"
	"errors"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestApplyRecordedMappingsTransaction(t *testing.T) {
	s := auditTestStorage(t, 110)
	ctx := audit.WithActor(context.Background(), "recorder")
	first := models.RestStub{ProjectId: 1, Name: "one", Path: "/one", Method: "GET", Type: "text", ResponseStatus: 200, ResponseBody: "original", QueryParams: "{}", ResponseSequence: "[]"}
	other := first
	other.Name, other.Path = "other", "/other"
	if err := s.SaveStubs(ctx, []models.RestStub{first, other}); err != nil {
		t.Fatal(err)
	}
	read := func() []models.RestStub {
		t.Helper()
		rows, err := s.Stubs(ctx, "1")
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	before := read()
	var originalID, otherID int
	for _, row := range before {
		if row.Name == "one" {
			originalID = row.ID
		} else {
			otherID = row.ID
		}
	}
	plan := func(rows []models.RestStub) ([]models.RestStub, error) {
		if len(rows) != 2 || rows[0].ID != originalID {
			t.Fatalf("unexpected snapshot %v", rows)
		}
		updated := rows[0]
		updated.ResponseBody = "updated"
		added := first
		added.Name = "capture"
		return []models.RestStub{updated, added}, nil
	}
	if n, err := s.ApplyRecordedMappings(ctx, 1, plan); n != 0 || !errors.Is(err, storage.ErrConflict) {
		t.Fatal(n, err)
	}
	if got := read(); len(got) != 2 || got[0].ResponseBody != "original" || got[1].ResponseBody != "original" {
		t.Fatal(got)
	}
	n, err := s.ApplyRecordedMappings(ctx, 1, func(rows []models.RestStub) ([]models.RestStub, error) {
		delta, _ := plan(rows)
		priority := int32(6)
		delta[0].Priority = &priority
		return delta, nil
	})
	if n != 2 || err != nil {
		t.Fatal(n, err)
	}
	got := read()
	if len(got) != 3 {
		t.Fatal(got)
	}
	for _, row := range got {
		switch row.Name {
		case "one":
			if row.ID != originalID || row.ResponseBody != "updated" || row.EffectivePriority() != 6 {
				t.Fatal(row)
			}
		case "other":
			if row.ID != otherID || row.ResponseBody != "original" {
				t.Fatal(row)
			}
		case "capture":
			if row.ID == originalID || row.EffectivePriority() != 5 {
				t.Fatal(row)
			}
		default:
			t.Fatal(row)
		}
	}
	events, err := s.ProjectAuditEvents(ctx, 1, 0, 50, false)
	if err != nil || len(events) != 4 || events[0].Actor == nil || *events[0].Actor != "recorder" {
		t.Fatal(events, err)
	}
	enabled := true
	if err := s.PutOpenAPIContract(ctx, 1, models.OpenAPIContract{Document: "{}", Mode: "soft"}, nil, models.OpenAPIStubGeneration{GenerateDocument: &enabled}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyRecordedMappings(ctx, 1, plan); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
}
