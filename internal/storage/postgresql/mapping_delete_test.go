package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"SuperStub/internal/audit"
)

func TestMappingRemovalSingleVersion(t *testing.T) {
	s := auditTestStorage(t, 106)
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
