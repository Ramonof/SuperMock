package postgresql

import (
	"context"
	"errors"
	"os"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
)

func TestCSVTypesMigrationUpdatesAndRollback(t *testing.T) {
	s := auditTestStorage(t, 48)
	ctx := audit.WithActor(context.Background(), "editor")
	const original = "id,price\n001,2.50"
	if _, err := s.db.Exec(`INSERT INTO project_csv_sources(project_id,name,contents,columns,row_count) VALUES (1,'inventory',$1,'{id,price}',1)`, original); err != nil {
		t.Fatal(err)
	}
	migrate := func(direction string) {
		t.Helper()
		raw, err := os.ReadFile("../../../migrations/49_csv_column_types." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	migrate("up")
	old, err := s.CSVContents(ctx, 1, "inventory")
	if err != nil || len(old.ColumnTypes) != 0 || old.Contents != original {
		t.Fatal(old, err)
	}
	types := models.CSVColumnTypes{"price": {Type: "DECIMAL"}}
	updated, err := s.SaveCSVSource(ctx, 1, "inventory", models.CSVSourceChange{Types: types}, true)
	if err != nil || updated == nil || updated.ColumnTypes["price"].Type != "DECIMAL" {
		t.Fatal(updated, err)
	}
	if result, err := s.SaveCSVSource(ctx, 2, "inventory", models.CSVSourceChange{Types: types}, true); err != nil || result != nil {
		t.Fatal(result, err)
	}
	bad := "id,price\n001,unknown"
	if _, err := s.SaveCSVSource(ctx, 1, "inventory", models.CSVSourceChange{Contents: &bad}, true); !errors.Is(err, models.ErrInvalidCSVSource) {
		t.Fatal(err)
	}
	if _, err := s.SaveCSVSource(ctx, 1, "inventory", models.CSVSourceChange{Types: models.CSVColumnTypes{"price": {Type: "INTEGER"}}}, true); !errors.Is(err, models.ErrInvalidCSVSource) {
		t.Fatal(err)
	}
	got, err := s.CSVContents(ctx, 1, "inventory")
	if err != nil || got.Contents != original || got.ColumnTypes["price"].Type != "DECIMAL" {
		t.Fatal(got, err)
	}
	events, err := s.ProjectAuditEvents(ctx, 1, 0, 5, true)
	if err != nil || len(events) != 2 || len(events[0].ChangedFields) != 1 || events[0].ChangedFields[0] != "column_types" || events[0].Actor == nil || *events[0].Actor != "editor" {
		t.Fatal(events, err)
	}
	replacement := "id,price\n002,7"
	_, err = s.SaveCSVSource(ctx, 1, "inventory", models.CSVSourceChange{Contents: &replacement}, true)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.ListCSVSources(ctx, 1)
	if err != nil || len(list) != 1 || list[0].ColumnTypes["price"].Type != "DECIMAL" {
		t.Fatal(list, err)
	}
	updated, err = s.SaveCSVSource(ctx, 1, "inventory", models.CSVSourceChange{Contents: &bad, Types: models.CSVColumnTypes{}}, true)
	if err != nil || updated == nil || len(updated.ColumnTypes) != 0 {
		t.Fatal(updated, err)
	}
	migrate("down")
	var plain string
	if err := s.db.Get(&plain, `SELECT contents FROM project_csv_sources WHERE project_id=1 AND name='inventory'`); err != nil || plain != bad {
		t.Fatal(plain, err)
	}
}
