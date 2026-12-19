package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestSourceMetadataRevisionAndScope(t *testing.T) {
	s := auditTestStorage(t, 75)
	body := "sku,qty\nbox,6\n"
	ctx := context.Background()
	_, err := s.SaveCSVSource(ctx, 1, "stock", models.CSVSourceChange{Contents: &body, Types: models.CSVColumnTypes{"qty": {Type: "INTEGER"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	migrate := func(direction string) {
		t.Helper()
		migration, err := os.ReadFile("../../../migrations/76_source_metadata." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.db.Exec(string(migration)); err != nil {
			t.Fatal(err)
		}
	}
	migrate("up")
	_, err = s.db.Exec(`INSERT INTO external_database_connections VALUES('bb794157-e588-41ae-972f-cc1fa7fbe7a1','local','postgresql','localhost',5432,'stock','reader','disable','x');
        INSERT INTO project_database_sources VALUES(1,'stock','bb794157-e588-41ae-972f-cc1fa7fbe7a1','public','stock')`)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := s.AccessibleSources(ctx, 0, true, 0)
	if err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
	csv, db := entries[0], entries[1]
	scoped := models.WithSourceScope(ctx, csv.ID)
	m, data, err := s.SourceMetadata(scoped, csv, false)
	if err != nil || m.Version != 1 || m.LastUpdatedTime != nil || m.RowCount == nil || *m.RowCount != 1 || len(m.Columns) != 2 || m.Columns[0].Type.Name != "STRING" || m.Columns[1].Type.Name != "INTEGER" || data.Contents != "" {
		t.Fatal(m, data, err)
	}
	if _, _, err = s.SourceMetadata(scoped, db, false); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	name := "renamed"
	_, err = s.SaveCSVSource(scoped, 1, "stock", models.CSVSourceChange{Name: &name}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.SourceMetadata(scoped, csv, false); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	csv.Name = name
	m, data, err = s.SourceMetadata(scoped, csv, true)
	if err != nil || m.Version != 2 || m.LastUpdatedTime == nil || data.Contents != body {
		t.Fatal(m, data, err)
	}
	m, _, err = s.SourceMetadata(models.WithSourceScope(ctx, db.ID), db, false)
	if err != nil || m.Version != 1 || m.LastUpdatedTime == nil || m.Driver != "postgresql" {
		t.Fatal(m, err)
	}
	if err = s.RenameDatabaseSource(ctx, 1, "stock", "items"); err != nil {
		t.Fatal(err)
	}
	db.Name = "items"
	m, _, err = s.SourceMetadata(models.WithSourceScope(ctx, db.ID), db, false)
	if err != nil || m.Version != 2 {
		t.Fatal(m, err)
	}
	migrate("down")
	if entries, err = s.AccessibleSources(ctx, 0, true, 0); err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
}
