package postgresql

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
)

func TestCSVChangesShareProjectAuditCursor(t *testing.T) {
	s := auditTestStorage(t, 49)
	ctx := audit.WithActor(context.Background(), "csv editor")
	info := models.CSVSourceInfo{Name: "customers", Columns: []string{"key"}, RowCount: 1}
	save := func(data string, replace, want bool) {
		t.Helper()
		ok, err := s.SaveCSVSource(ctx, 1, info.Name, models.CSVSourceChange{Contents: &data}, replace)
		if err != nil || (ok != nil) != want {
			t.Fatal(ok, err)
		}
	}
	save("key\nprivate-first", false, true)
	save("key\nprivate-first", true, true)
	save("key\nduplicate", false, false)
	stub, err := s.SaveStub(ctx, models.RestStub{Name: "related", ProjectId: 1, Method: "GET", Path: "/one", Type: "text", QueryParams: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	save("key\nprivate-second", true, true)
	if err := s.DeleteCSVSource(ctx, 1, info.Name); err != nil {
		t.Fatal(err)
	}
	events, err := s.ProjectAuditEvents(ctx, 1, 0, 2, true)
	if err != nil || len(events) != 2 || events[0].Action != "deleted" || events[1].Action != "updated" || strings.Join(events[1].ChangedFields, ",") != "contents" {
		t.Fatal(events, err)
	}
	for _, e := range events {
		raw, err := json.Marshal(e)
		if err != nil || strings.Contains(string(raw), "private-") || strings.Contains(string(raw), "stub_id") || e.ResourceName != "customers" || e.ResourceType != "data_source" || e.Actor == nil || *e.Actor != "csv editor" {
			t.Fatal(string(raw), err)
		}
	}
	next, err := s.ProjectAuditEvents(ctx, 1, events[1].ID, 10, true)
	if err != nil || len(next) != 2 || next[0].StubID != stub.ID || next[1].Action != "created" {
		t.Fatal(next, err)
	}
	stubs, err := s.ProjectAuditEvents(ctx, 1, 0, 10, false)
	if err != nil || len(stubs) != 1 || stubs[0].StubID != stub.ID {
		t.Fatal(stubs, err)
	}
	other, err := s.ProjectAuditEvents(ctx, 2, 0, 10, true)
	if err != nil || len(other) != 0 {
		t.Fatal(other, err)
	}
	for version := 49; version >= 44; version-- {
		files, err := filepath.Glob(fmt.Sprintf("../../../migrations/%d_*.down.sql", version))
		if err != nil || len(files) != 1 {
			t.Fatal(files, err)
		}
		down, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.db.Exec(string(down)); err != nil {
			t.Fatal(err)
		}
	}
	var remaining int
	if err = s.db.Get(&remaining, "SELECT count(*) FROM stub_audit_events"); err != nil || remaining != 1 {
		t.Fatal(remaining, err)
	}
}
