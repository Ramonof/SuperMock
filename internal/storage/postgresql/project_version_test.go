package postgresql

import (
	"os"
	"testing"
)

func TestProjectVersionHistoryIsTransactional(t *testing.T) {
	s := auditTestStorage(t, 49)
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	migrate := func(direction string) {
		t.Helper()
		data, err := os.ReadFile("../../../migrations/50_project_versions." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		run(string(data))
	}
	scalar := func(q string, want string) {
		t.Helper()
		var actual string
		if err := s.db.Get(&actual, q); err != nil || actual != want {
			t.Fatalf("%s: got %q, want %q: %v", q, actual, want, err)
		}
	}
	run(`INSERT INTO reststubs(project_id,name,path,method,response_body) VALUES(1,'old','/old','GET','before')`)
	migrate("up")
	scalar(`SELECT following->>'response_body' FROM project_version_changes`, "before")
	run(`BEGIN;
		SELECT set_config('supermock.audit_actor','editor',true);
		UPDATE reststubs SET response_body='temporary' WHERE project_id=1;
		UPDATE reststubs SET response_body='after' WHERE project_id=1;
		INSERT INTO grpc_stubs(project_id,name,path,response_body) VALUES(1,'service','example.Service.Get','{}');
		COMMIT`)
	scalar(`SELECT count(*) FROM project_versions`, "2")
	scalar(`SELECT count(*) FROM project_version_changes WHERE version_id=(SELECT id FROM project_versions WHERE actor='editor')`, "2")
	scalar(`SELECT (previous->>'response_body')||'/'||(following->>'response_body') FROM project_version_changes WHERE previous IS NOT NULL`, "before/after")
	run(`UPDATE reststubs SET response_sequence_index=1; UPDATE reststubs SET response_body=response_body;
		BEGIN; UPDATE reststubs SET response_body='rollback'; ROLLBACK;
		BEGIN; UPDATE reststubs SET response_body='transient'; UPDATE reststubs SET response_body='after'; COMMIT`)
	scalar(`SELECT count(*) FROM project_versions`, "2")
	scalar(`SELECT count(*) FROM project_version_changes WHERE following ? 'response_sequence_index'`, "0")
	run(`DELETE FROM reststubs WHERE project_id=1`)
	scalar(`SELECT previous->>'response_body' FROM project_version_changes WHERE following IS NULL`, "after")
	scalar(`SELECT following->>'response_body' FROM project_version_changes JOIN project_versions ON id=version_id WHERE baseline`, "before")
	run(`INSERT INTO projects(name) VALUES('second'); UPDATE grpc_stubs SET project_id=2 WHERE project_id=1`)
	scalar(`SELECT count(*) FROM project_version_changes c JOIN project_versions v ON v.id=c.version_id WHERE v.project_id=2 AND c.previous IS NULL AND c.asset='grpc_stub'`, "1")
	run(`INSERT INTO project_chaos(project_id,settings) VALUES(2,'{}');
		DELETE FROM grpc_stubs WHERE project_id=2; DELETE FROM projects WHERE id=2`)
	scalar(`SELECT count(*) FROM project_versions WHERE project_id=2`, "0")
	migrate("down")
	run(`INSERT INTO project_chaos(project_id,settings) VALUES(1,'{}')`)
}
