package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
)

func TestProjectCSVShareTracksOwnerAndCascade(t *testing.T) {
	s := auditTestStorage(t, 56)
	ctx := audit.WithActor(context.Background(), "CSV editor")
	if _, err := s.db.Exec("INSERT INTO projects(name) VALUES ('recipient'),('uninvited')"); err != nil {
		t.Fatal(err)
	}
	first, second := "id\n01", "id\n02"
	save := func(project int, data string, replace bool) {
		t.Helper()
		info, err := s.SaveCSVSource(ctx, project, "catalog", models.CSVSourceChange{Contents: &data, Types: models.CSVColumnTypes{"id": {Type: "INTEGER"}}}, replace)
		if err != nil || info == nil {
			t.Fatal(info, err)
		}
	}
	save(1, first, false)
	save(2, "id\n99", false)
	check := func(recipient int, want string) {
		t.Helper()
		got, err := s.SharedCSVContents(ctx, recipient, 1, "catalog")
		if want == "" {
			if !errors.Is(err, sql.ErrNoRows) {
				t.Fatal("ungranted read", err)
			}
			return
		}
		if err != nil || got.Contents != want || got.ColumnTypes["id"].Type != "INTEGER" {
			t.Fatal(got, err)
		}
	}
	check(2, "")
	for range 2 {
		if err := s.SetCSVSourceShare(ctx, 1, "catalog", 2, true); err != nil {
			t.Fatal(err)
		}
	}
	recipients, err := s.CSVSourceRecipients(ctx, 1, "catalog")
	if err != nil || len(recipients) != 1 || recipients[0] != 2 {
		t.Fatal(recipients, err)
	}
	list, err := s.ListSharedCSVSources(ctx, 2)
	if err != nil || len(list) != 1 || list[0].SourceProjectID != 1 || list[0].Name != "catalog" {
		t.Fatal(list, err)
	}
	check(2, first)
	check(3, "")
	save(1, second, true)
	check(2, second)
	for range 2 {
		if err := s.SetCSVSourceShare(ctx, 1, "catalog", 2, false); err != nil {
			t.Fatal(err)
		}
	}
	check(2, "")
	if err := s.SetCSVSourceShare(ctx, 1, "catalog", 2, true); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCSVSource(ctx, 1, "catalog"); err != nil {
		t.Fatal(err)
	}
	save(1, first, false)
	check(2, "")
	own, err := s.CSVContents(ctx, 2, "catalog")
	if err != nil || own.Contents != "id\n99" {
		t.Fatal(own, err)
	}
	if err := s.SetCSVSourceShare(ctx, 1, "catalog", 555, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	var grants, revokes int
	err = s.db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE action='created'),count(*) FILTER (WHERE action='deleted')
        FROM project_resource_audit_events WHERE project_id=1 AND resource_type='data_source_share'
        AND resource_name='catalog -> project 2' AND actor='CSV editor'`).Scan(&grants, &revokes)
	if err != nil || grants != 2 || revokes != 2 {
		t.Fatal(grants, revokes, err)
	}

}
