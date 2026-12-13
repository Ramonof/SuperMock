package postgresql

import (
	"context"
	"errors"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestRenameCSVSourceRetainsGrantsAndOnlyRewritesLiveBindings(t *testing.T) {
	s := auditTestStorage(t, 63)
	ctx := context.Background()
	_, err := s.db.Exec(`INSERT INTO projects(name) VALUES('recipient'),('uninvited');
        INSERT INTO reststubs(project_id,name,path,method,request_conditions) VALUES
        (1,'local','/stock','GET','{"dataSource":{"name":"a"}}'),
        (2,'remote','/shared','GET','{"dataSource":{"name":"a","sourceProjectId":1,"where":"id=1"}}'),
        (2,'own','/local','GET','{"dataSource":{"name":"a"}}'),
        (3,'ungranted','/x','GET','{"dataSource":{"name":"a","sourceProjectId":1}}'),
        (1,'db','/db','GET','{"dataSource":{"name":"a","kind":"database"}}'),
        (1,'collision','/stock','GET','{"dataSource":{"name":"conflict"}}')`)
	if err != nil {
		t.Fatal(err)
	}
	contents := "id\n1"
	for _, project := range []int{1, 2} {
		if _, err = s.SaveCSVSource(ctx, project, "a", models.CSVSourceChange{Contents: &contents, Types: models.CSVColumnTypes{"id": {Type: "INTEGER"}}}, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.SaveCSVSource(ctx, 1, "b", models.CSVSourceChange{Contents: &contents}, false); err != nil {
		t.Fatal(err)
	}
	if err = s.SetCSVSourceShare(ctx, 1, "a", 2, true); err != nil {
		t.Fatal(err)
	}
	rename := func(name string) error {
		_, err := s.SaveCSVSource(ctx, 1, "a", models.CSVSourceChange{Name: &name}, true)
		return err
	}
	if err := rename("b"); !errors.Is(err, models.ErrCSVNameConflict) {
		t.Fatal(err)
	}
	if err := rename("conflict"); !errors.Is(err, models.ErrCSVBindingConflict) {
		t.Fatal(err)
	}
	if err := rename("final"); err != nil {
		t.Fatal(err)
	}
	data, err := s.SharedCSVContents(ctx, 2, 1, "final")
	if err != nil || data.Contents != contents || data.ColumnTypes["id"].Type != "INTEGER" {
		t.Fatal(data, err)
	}
	var ok bool
	err = s.db.Get(&ok, `SELECT (SELECT count(*)=2 FROM reststubs WHERE name IN ('remote','local') AND request_conditions#>>'{dataSource,name}'='final') AND
        (SELECT count(*)=3 FROM reststubs WHERE name IN ('own','ungranted','db') AND request_conditions#>>'{dataSource,name}'='a')
        AND (SELECT request_conditions#>>'{dataSource,where}'='id=1' FROM reststubs WHERE name='remote')
        AND NOT EXISTS(SELECT FROM project_csv_sources WHERE project_id=1 AND name IN ('a','conflict'))`)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
}
