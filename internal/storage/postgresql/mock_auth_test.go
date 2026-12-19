package postgresql

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
)

func TestMockAuthAuditAndIsolation(t *testing.T) {
	s := auditTestStorage(t, 89)
	ctx := audit.WithActor(context.Background(), "alice")
	check := func(project int, want models.MockAuth) {
		t.Helper()
		got, err := s.MockAuth(ctx, project)
		if err != nil || got != want {
			t.Fatalf("project %d: %+v %v", project, got, err)
		}
	}
	none := models.MockAuth{Kind: "none"}
	check(1, none)
	auth := models.MockAuth{Kind: "basic", Username: "private-robot", Secret: "private-verifier"}
	for _, value := range []models.MockAuth{auth, {Kind: "basic", Username: auth.Username, Secret: "private-replacement"}, none, none} {
		if err := s.SetMockAuth(ctx, 1, value); err != nil {
			t.Fatal(err)
		}
		check(1, value)
		check(2, none)
	}
	events, err := s.ProjectAuditEvents(ctx, 1, 0, 10, true)
	if err != nil || len(events) != 3 || events[1].Actor == nil || *events[1].Actor != "alice" || strings.Join(events[1].ChangedFields, ",") != "secret" {
		t.Fatal(events, err)
	}
	data, err := json.Marshal(events)
	if err != nil || strings.Contains(string(data), "private-") {
		t.Fatal("stored credentials in history", err)
	}
}
