package postgresql

import (
	"context"
	"errors"
	"os"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestWholeProjectRestore(t *testing.T) {
	t.Run("before UUID migration", func(t *testing.T) { checkWholeProjectRestore(t, 70) })
	t.Run("with UUIDs", func(t *testing.T) { checkWholeProjectRestore(t, 106) })
}

func checkWholeProjectRestore(t *testing.T, version int) {
	s := auditTestStorage(t, version)
	// Exercise both legacy stub layouts with the current project settings schema.
	for _, name := range []string{"110_openapi_portal_oidc", "111_journal_client_ip", "116_journal_responses"} {
		data, err := os.ReadFile("../../../migrations/" + name + ".up.sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.db.Exec(string(data)); err != nil {
			t.Fatal(err)
		}
	}
	ctx := audit.WithActor(context.Background(), "editor")
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	history := func() []models.ProjectVersion {
		t.Helper()
		h, err := s.ProjectVersions(ctx, 1, 0, 100)
		if err != nil || len(h) == 0 {
			t.Fatal(h, err)
		}
		return h
	}
	oldSet := descriptorWithMethods(t, "orders", "cart")
	if err := s.ReplaceDescriptorSet(ctx, 1, oldSet, []string{"orders", "cart"}); err != nil {
		t.Fatal(err)
	}
	run(`BEGIN;
		INSERT INTO rest_rate_limits(project_id,name,rate,unit,burst,is_default) VALUES(1,'daily',2,'days',1,true);
		INSERT INTO reststubs(project_id,name,method,path,rate_limit_name,request_conditions)
		VALUES(1,'left','GET','/left','daily','{"scenario":{"name":"A"}}'),(1,'right','GET','/right',NULL,'{"scenario":{"name":"B"}}');
		INSERT INTO grpc_stubs(project_id,name,path,response_body) VALUES(1,'one','orders.Catalog.Get','{}'),(1,'two','cart.Catalog.Get','{}');
		INSERT INTO project_openapi_contracts(project_id,document) VALUES(1,'old contract');
		INSERT INTO project_graphql_schemas(project_id,document) VALUES(1,'type Query { id: ID }');
		INSERT INTO project_response_delays VALUES(1,'{"type":"fixed","milliseconds":10}');
		INSERT INTO project_chaos VALUES(1,'{"enabled":false}');
		INSERT INTO project_journal_capture(project_id,record_url,record_client_ip,record_responses) VALUES(1,true,true,true);
		COMMIT`)
	selected := history()[0].ID
	run(`BEGIN;
		UPDATE reststubs SET path='/temp',name='temp',request_conditions='{}' WHERE id=1;
		UPDATE reststubs SET path='/left',name='left',request_conditions='{"scenario":{"name":"A"}}' WHERE id=2;
		UPDATE reststubs SET path='/right',name='right',request_conditions='{"scenario":{"name":"B"}}' WHERE id=1;
		UPDATE grpc_stubs SET path='temp',name='temp' WHERE id=1;
		UPDATE grpc_stubs SET path='orders.Catalog.Get',name='one' WHERE id=2;
		UPDATE grpc_stubs SET path='cart.Catalog.Get',name='two' WHERE id=1;
		DELETE FROM rest_rate_limits;
		INSERT INTO rest_rate_limits(project_id,name,rate,unit,burst,is_default) VALUES(1,'hourly',1,'hours',0,true);
		UPDATE reststubs SET rate_limit_name='hourly' WHERE id=2;
		DELETE FROM project_chaos; DELETE FROM project_response_delays;
		UPDATE project_openapi_contracts SET document='new contract',revision=DEFAULT;
		UPDATE project_graphql_schemas SET document='type Query { value: String }',revision=DEFAULT;
		UPDATE project_journal_capture SET record_url=false,record_client_ip=false,record_responses=false;
		COMMIT`)
	if err := s.ReplaceDescriptorSet(ctx, 1, descriptorWithMethods(t, "billing"), []string{"billing"}); err != nil {
		t.Fatal(err)
	}
	run(`UPDATE rest_scenarios SET state='In progress';
		UPDATE reststubs SET response_sequence_index=9 WHERE id=1;
		INSERT INTO rest_request_logs(project_id,stub_id,method,path,status,matched) VALUES(1,1,'GET','/right',200,true)`)
	before := history()
	restore := func(head int64) (int64, error) {
		return s.RestoreVersionAsset(ctx, 1, selected, models.VersionRestore{Scope: "project", Head: head})
	}
	if _, err := restore(selected); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("stale project restore", err)
	}
	expected, err := s.ProjectVersionDiff(ctx, 1, selected, true, "", "")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, c := range expected.Changes {
		kinds[c.Asset] = true
	}
	if len(kinds) != 10 {
		t.Fatal(kinds)
	}
	head, err := restore(before[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := s.JournalSettings(ctx, 1)
	if err != nil || !settings.RecordResponses || !settings.RecordClientIP || !settings.RecordURL {
		t.Fatal("journal settings not restored", settings, err)
	}
	after := history()
	if head != after[0].ID || len(after) != len(before)+1 || after[0].Count != len(expected.Changes) || after[0].Actor == nil || *after[0].Actor != "editor" {
		t.Fatal(after)
	}
	diff, err := s.ProjectVersionDiff(ctx, 1, selected, true, "", "")
	if err != nil || len(diff.Changes) != 0 {
		t.Fatal(diff, err)
	}
	var retained bool
	err = s.db.Get(&retained, `SELECT (SELECT count(*)=2 FROM rest_scenarios WHERE state='In progress') AND EXISTS
		(SELECT FROM rest_request_logs l JOIN reststubs r ON r.id=l.stub_id
		 WHERE l.path='/right' AND r.name='left' AND r.response_sequence_index=9 AND r.rate_limit_name='daily')`)
	if err != nil || !retained {
		t.Fatal("live scenario or log link lost", err)
	}
	if again, err := restore(head); err != nil || again != head {
		t.Fatal("no-op restore", again, err)
	}
	// An original ID is now owned by another project. Even earlier changes
	// in the same restore must roll back when the gRPC stage conflicts.
	run(`INSERT INTO projects(name) VALUES('other'); UPDATE grpc_stubs SET project_id=2 WHERE id=1;
		UPDATE reststubs SET response_body='keep' WHERE id=2`)
	conflict := history()[0].ID
	if _, err := restore(conflict); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	var body string
	if err := s.db.Get(&body, "SELECT response_body FROM reststubs WHERE id=2"); err != nil || body != "keep" || history()[0].ID != conflict {
		t.Fatal(body, err)
	}
}

func TestRestoreConstraintsPreserveOrdinaryRouteConflicts(t *testing.T) {
	s := auditTestStorage(t, 70)
	ctx := context.Background()
	base := models.RestStub{ProjectId: 1, Name: "one", Path: "/same", Method: "GET", Type: "text", QueryParams: "{}"}
	if _, err := s.SaveStub(ctx, base); err != nil {
		t.Fatal(err)
	}
	base.Name = "two"
	for _, migration := range []string{"", "down", "up"} {
		if migration != "" {
			raw, err := os.ReadFile("../../../migrations/53_deferred_restore_constraints." + migration + ".sql")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.db.Exec(string(raw)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.SaveStub(ctx, base); !errors.Is(err, storage.ErrConflict) {
			t.Fatal(migration, err)
		}
	}
}
