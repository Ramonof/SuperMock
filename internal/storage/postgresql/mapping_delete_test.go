package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"SuperStub/internal/audit"
)

func TestMappingRemovalSingleVersion(t *testing.T) {
	s := auditTestStorage(t, 107)
	ctx := audit.WithActor(context.Background(), "batch")
	if _, err := s.db.Exec(`INSERT INTO projects(name) VALUES('other');
 INSERT INTO reststubs(project_id,name,path,method) VALUES(1,'a','/a','GET'),(1,'b','/b','GET'),(2,'c','/c','GET')`); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveMappings(ctx, 1, []string{"1", "3"}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err := s.RemoveMappings(ctx, 1, []string{"1", "2"}); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := s.db.Get(&ok, `SELECT count(DISTINCT v.id)=1 AND count(*)=2 AND (SELECT array_agg(id) FROM reststubs)=ARRAY[3]
 FROM project_versions v JOIN project_version_changes c ON c.version_id=v.id
 WHERE v.project_id=1 AND v.actor='batch' AND c.asset='rest_stub' AND c.following IS NULL`); err != nil || !ok {
		t.Fatal(err, ok)
	}
	var events int
	if err := s.db.Get(&events, "SELECT count(*) FROM project_audit_events WHERE actor='batch'"); err != nil || events != 2 {
		t.Fatal(err, events)
	}
}

func TestMappingRemovalAllIsScopedAndAtomic(t *testing.T) {
	s := auditTestStorage(t, 107)
	ctx := audit.WithActor(context.Background(), "clear")
	if _, err := s.db.Exec(`INSERT INTO projects(name) VALUES('other');
 INSERT INTO reststubs(project_id,name,path,method) VALUES(1,'a','/a','GET'),(1,'b','/b','GET'),(2,'c','/c','GET');
 INSERT INTO rest_request_logs(project_id,stub_id,method,path,status,matched) VALUES(1,1,'GET','/a',200,true);
 INSERT INTO grpc_stubs(project_id,name,path,response_body) VALUES(1,'health','example.Health.Get','{}');
 CREATE FUNCTION skip_one() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN IF OLD.name='b' THEN RETURN NULL; END IF; RETURN OLD; END $$;
 CREATE TRIGGER keep_one BEFORE DELETE ON reststubs FOR EACH ROW EXECUTE FUNCTION skip_one()`); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAllMappings(ctx, 1); err == nil {
		t.Fatal("partial delete committed")
	}
	var count int
	if err := s.db.Get(&count, "SELECT count(*) FROM reststubs"); err != nil || count != 3 {
		t.Fatal(err, count)
	}
	if _, err := s.db.Exec("DROP TRIGGER keep_one ON reststubs"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAllMappings(ctx, 1); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := s.db.Get(&ok, `SELECT (SELECT array_agg(project_id) FROM reststubs)=ARRAY[2]
 AND EXISTS(SELECT FROM grpc_stubs WHERE name='health' AND project_id=1)
 AND EXISTS(SELECT FROM rest_request_logs WHERE project_id=1 AND path='/a')
 AND (SELECT count(*) FROM project_versions WHERE actor='clear')=1
 AND (SELECT count(*) FROM project_audit_events WHERE actor='clear')=2`); err != nil || !ok {
		t.Fatal(ok, err)
	}
}
