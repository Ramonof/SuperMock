package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
)

func TestSourceRolesFollowIdentityAndLiveMembership(t *testing.T) {
	s := auditTestStorage(t, 75)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.db.Exec(`INSERT INTO users(username,password_hash,role) VALUES('owner','','user'),('reader','','user'),('other','','user');
		INSERT INTO teams(name) VALUES('qa');
		INSERT INTO team_members VALUES(1,2);
		INSERT INTO external_database_connections VALUES('bb794157-e588-41ae-972f-cc1fa7fbe7a1','local','postgresql','localhost',5432,'stock','reader','disable','x');
		INSERT INTO project_database_sources VALUES(1,'catalog','bb794157-e588-41ae-972f-cc1fa7fbe7a1','public','stock')`)
	must(err)
	body := "sku\nbox\n"
	owner := audit.WithActor(ctx, "owner")
	_, err = s.SaveCSVSource(owner, 1, "catalog", models.CSVSourceChange{Contents: &body}, false)
	must(err)
	list := func(user int, admin bool, roles ...string) []models.SourceEntry {
		t.Helper()
		entries, err := s.AccessibleSources(ctx, user, admin, 0)
		must(err)
		if len(entries) != len(roles) {
			t.Fatal(entries, roles)
		}
		for i, role := range roles {
			if entries[i].Role != role {
				t.Fatal(entries)
			}
		}
		return entries
	}
	csv := list(1, false, "admin")[0]
	db := list(0, true, "admin", "admin")[1]
	if csv.Kind != "csv" || db.Kind != "database" || db.ID == csv.ID {
		t.Fatal(csv, db)
	}
	list(2, false)
	must(s.SetSourceRole(ctx, csv.ID, "team", 1, "editor"))
	must(s.SetSourceRole(ctx, csv.ID, "user", 2, "viewer"))
	list(2, false, "editor")
	page, total, err := s.SourcePage(ctx, 2, false, 0, "TaL", 1, 0)
	if err != nil || len(page) != 1 || page[0].ID != csv.ID || total != 1 {
		t.Fatal(page, total, err)
	}
	page, total, err = s.SourcePage(ctx, 0, true, 0, "CAT", 1, 1)
	if err != nil || len(page) != 1 || page[0].ID != db.ID || total != 2 {
		t.Fatal(page, total, err)
	}
	page, total, err = s.SourcePage(ctx, 2, false, 0, "", 1, 1)
	if err != nil || len(page) != 0 || total != 1 {
		t.Fatal(page, total, err)
	}
	for _, literal := range []string{"%", "_", "'"} {
		page, total, err = s.SourcePage(ctx, 0, true, 0, literal, 1, 0)
		if err != nil || len(page) != 0 || total != 0 {
			t.Fatal(page, total, err)
		}
	}
	list(3, false)
	must(s.SetSourceRole(ctx, csv.ID, "user", 2, "admin"))
	list(2, false, "admin")
	must(s.SetSourceRole(ctx, csv.ID, "user", 2, ""))
	list(2, false, "editor")
	must(s.SetTeamMember(ctx, 1, 2, false))
	list(2, false)
	must(s.SetTeamMember(ctx, 1, 2, true))
	if err := s.SetSourceRole(ctx, csv.ID, "user", 444, "viewer"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	subjects, err := s.SourceSubjects(ctx, csv.ID)
	if err != nil || len(subjects) != 4 || subjects[0].Name != "qa" || subjects[0].Role != "editor" {
		t.Fatal(subjects, err)
	}
	scoped := models.WithSourceScope(ctx, csv.ID)
	newName := "items"
	_, err = s.SaveCSVSource(scoped, 1, "catalog", models.CSVSourceChange{Name: &newName}, true)
	must(err)
	if got := list(2, false, "editor")[0]; got.Name != newName || got.ID != csv.ID {
		t.Fatal(got)
	}
	if err := s.DeleteDatabaseSource(scoped, 1, "catalog"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("cross-kind delete", err)
	}
	must(s.DeleteCSVSource(scoped, 1, newName))
	_, err = s.SaveCSVSource(ctx, 1, newName, models.CSVSourceChange{Contents: &body}, false)
	must(err)
	list(2, false)
	if _, err := s.CSVContents(scoped, 1, newName); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("recreated source inherited read", err)
	}
	if err := s.DeleteCSVSource(scoped, 1, newName); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("recreated source inherited delete", err)
	}
	must(s.SetSourceRole(ctx, db.ID, "team", 1, "viewer"))
	must(s.RenameDatabaseSource(models.WithSourceScope(ctx, db.ID), 1, "catalog", "renamed"))
	if got := list(2, false, "viewer")[0]; got.Name != "renamed" || got.ID != db.ID {
		t.Fatal(got)
	}
	must(s.DeleteTeam(ctx, 1))
	list(2, false)
	must(s.DeleteDatabaseSource(models.WithSourceScope(ctx, db.ID), 1, "renamed"))
	list(0, true, "admin")
}
