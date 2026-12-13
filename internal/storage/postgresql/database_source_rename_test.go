package postgresql

import (
	"SuperStub/internal/audit"
	"SuperStub/internal/dbsource"
	"context"
	"errors"
	"testing"
)

func TestRenameDatabaseSourcePreservesProjectBindings(t *testing.T) {
	s := auditTestStorage(t, 62)
	ctx := audit.WithActor(context.Background(), "editor")
	const id = "c98354a3-4b69-4f75-bfde-7f638c486d0f"
	_, err := s.db.Exec(`INSERT INTO external_database_connections(id,name,driver,host,port,database_name,username,ssl_mode,password_envelope)
        VALUES($1,'one','postgresql','localhost',5432,'test','reader','verify-full','');
        `, id)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(`INSERT INTO projects(name) VALUES('other');
      INSERT INTO reststubs(project_id,name,path,method,request_conditions) VALUES
      (1,'live','/buy','GET','{"dataSource":{"name":"old","kind":"database","where":"id=3"}}'),
      (1,'csv','/local','GET','{"dataSource":{"name":"old","kind":"csv"}}'),
      (2,'other','/buy','GET','{"dataSource":{"name":"old","kind":"database"}}'),
      (1,'future','/buy','GET','{"dataSource":{"name":"collision","kind":"database","where":"id=3"}}')`)
	if err != nil {
		t.Fatal(err)
	}
	table := dbsource.Table{ConnectionID: id, Schema: "public", Relation: "stock", Name: "old"}
	for _, name := range []string{"old", "taken"} {
		table.Name = name
		if err := s.SaveDatabaseSource(ctx, 1, table, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SaveDatabaseSource(ctx, 1, table, "old"); !errors.Is(err, dbsource.ErrSourceExists) {
		t.Fatal("source name conflict", err)
	}
	table.Name = "collision"
	if err := s.SaveDatabaseSource(ctx, 1, table, "old"); !errors.Is(err, dbsource.ErrBindingConflict) {
		t.Fatal("stub route conflict", err)
	}
	table.Name = "new"
	if err := s.SaveDatabaseSource(ctx, 1, table, "old"); err != nil {
		t.Fatal("rename after rolled back conflicts", err)
	}
	var ok bool
	err = s.db.Get(&ok, `SELECT (SELECT request_conditions->'dataSource'='{"name":"new","kind":"database","where":"id=3"}'::jsonb FROM reststubs WHERE name='live')
        AND (SELECT count(*)=2 FROM reststubs WHERE request_conditions#>>'{dataSource,name}'='old')
        AND EXISTS(SELECT FROM project_resource_audit_events WHERE resource_name='new' AND actor='editor' AND changed_fields=ARRAY['name'])
        AND NOT EXISTS(SELECT FROM project_database_sources WHERE name IN ('old','collision'))`)
	if err != nil || !ok {
		t.Fatal("bindings and audit", ok, err)
	}
}
