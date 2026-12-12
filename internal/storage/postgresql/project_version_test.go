package postgresql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"testing"
)

func TestProjectVersionDiff(t *testing.T) {
	s := auditTestStorage(t, 50)
	ctx := context.Background()
	run := func(q string) {
		t.Helper()
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	run(`INSERT INTO reststubs(project_id,name,method,path,response_body) VALUES(1,'Welcome','GET','/a','one')`)
	first, err := s.ProjectVersions(ctx, 1, 0, 5)
	if err != nil || len(first) != 1 || first[0].Count != 1 {
		t.Fatal(first, err)
	}
	start := first[0].ID
	run(`BEGIN; UPDATE reststubs SET response_body='two';
		INSERT INTO grpc_descriptor_sets(project_id,contents) VALUES(1,decode('8081ff','hex')); COMMIT`)
	run(`UPDATE reststubs SET response_body='three'`)
	all, err := s.ProjectVersions(ctx, 1, 0, 10)
	if err != nil || len(all) != 3 || all[1].Count != 2 {
		t.Fatal(all, err)
	}
	older, err := s.ProjectVersions(ctx, 1, all[1].ID, 1)
	if err != nil || len(older) != 1 || older[0].ID != start {
		t.Fatal(older, err)
	}
	summary, err := s.ProjectVersionDiff(ctx, 1, start, true, "", "")
	if err != nil || summary.Head != all[0].ID || len(summary.Changes) != 2 || summary.Changes[1].Action != "updated" ||
		summary.Changes[1].Name != "Welcome" || summary.Changes[1].Before != nil || summary.Changes[1].After != nil {
		t.Fatal(summary, err)
	}
	for _, tc := range []struct {
		version  int64
		latest   bool
		old, new string
	}{{start, true, "one", "three"}, {all[1].ID, false, "one", "two"}} {
		result, err := s.ProjectVersionDiff(ctx, 1, tc.version, tc.latest, "rest_stub", "1")
		if err != nil || len(result.Changes) != 1 {
			t.Fatal(result, err)
		}
		for _, side := range []struct {
			raw  json.RawMessage
			want string
		}{{result.Changes[0].Before, tc.old}, {result.Changes[0].After, tc.new}} {
			var stub map[string]any
			if err := json.Unmarshal(side.raw, &stub); err != nil || stub["response_body"] != side.want {
				t.Fatal(stub, err)
			}
		}
	}
	d, err := s.ProjectVersionDiff(ctx, 1, start, true, "grpc_descriptor", "1")
	if err != nil || len(d.Changes) != 1 || string(d.Changes[0].After) != `{"bytes": 3}` {
		t.Fatal(d, err)
	}
	for _, project := range []int{1, 2} {
		if _, err := s.ProjectVersionDiff(ctx, project, start, false, "grpc_descriptor", "1"); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(project, err)
		}
	}
	if _, err := s.ProjectVersionDiff(ctx, 2, start, false, "", ""); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	run(`DELETE FROM grpc_descriptor_sets; UPDATE reststubs SET response_body='one'`)
	d, err = s.ProjectVersionDiff(ctx, 1, start, true, "", "")
	if err != nil || len(d.Changes) != 0 {
		t.Fatal(d, err)
	}
	assertSide := func(version int64, asset string, latest bool, want string) {
		t.Helper()
		d, err := s.ProjectVersionDiff(ctx, 1, version, latest, asset, "1")
		if err != nil || len(d.Changes) != 1 || d.Changes[0].CurrentSide != want {
			t.Fatalf("version %d, %s: wanted %q, got %+v, %v", version, asset, want, d, err)
		}
	}
	assertSide(start, "rest_stub", false, "after")
	assertSide(all[1].ID, "rest_stub", false, "before")
	assertSide(all[1].ID, "grpc_descriptor", false, "before")
	run(`UPDATE reststubs SET response_body='four'`)
	assertSide(all[1].ID, "rest_stub", false, "")
	assertSide(all[1].ID, "rest_stub", true, "after")
	run(`INSERT INTO grpc_descriptor_sets(id,project_id,contents) VALUES(1,1,decode('9091ff','hex'))`)
	assertSide(all[1].ID, "grpc_descriptor", false, "")
	run(`UPDATE grpc_descriptor_sets SET contents=decode('8081ff','hex')`)
	assertSide(all[1].ID, "grpc_descriptor", false, "after")

}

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
