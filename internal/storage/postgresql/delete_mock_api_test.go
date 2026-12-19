package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/storage"
)

func TestDeleteMockAPIAtomicAccessAndIsolation(t *testing.T) {
	s := auditTestStorage(t, 101)
	ctx := audit.WithActor(context.Background(), "manager")
	exec := func(query string) {
		t.Helper()
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	count := func(query string, want int) {
		t.Helper()
		var n int
		if err := s.db.Get(&n, query); err != nil || n != want {
			t.Fatal(query, n, err)
		}
	}
	exec(`INSERT INTO users(id,username,password_hash,role) VALUES
        (1,'operator','','admin'),(2,'manager','','user'),(3,'writer','','user'),(4,'reader','','user');
        INSERT INTO projects(name) VALUES('keep');
        INSERT INTO role_models(project_id,user_id,role) VALUES (1,3,'write'),(1,4,'read');
        INSERT INTO teams(name) VALUES ('qa');
        INSERT INTO team_members(team_id,user_id) VALUES (1,2);
        INSERT INTO project_team_roles(project_id,team_id,role) VALUES(1,1,'admin');
        INSERT INTO reststubs(project_id,name,path,method,type,response_body) VALUES(1,'delete','/ok','GET','text','ok'),(2,'keep','/ok','GET','text','ok');
        INSERT INTO grpc_protos(project_id,service_name,proto_file) VALUES(1,'sample.Svc','test');
        INSERT INTO grpc_stubs(project_id,name,path,response_body) VALUES(1,'rpc','/sample.Svc/Ping','{}');
        INSERT INTO rest_request_logs(project_id,method,path,status,matched) VALUES(1,'GET','/ok',200,true);
        INSERT INTO workspace_invitations(sender_id,recipient,role,token_hash,project_id,project_role)
            VALUES(1,'user@example.org','organisation_member',decode(repeat('11',32),'hex'),1,'read');
        CREATE TABLE hold_project (project_id int REFERENCES projects(id));
        INSERT INTO hold_project VALUES(1)`)
	for _, id := range []int{3, 4, 999} {
		if err := s.DeleteMockAPI(ctx, id, 1); !errors.Is(err, storage.ErrNotProjectAdmin) {
			t.Fatal(id, err)
		}
	}
	if err := s.DeleteMockAPI(ctx, 2, 1); err == nil || errors.Is(err, storage.ErrNotProjectAdmin) {
		t.Fatal("expected constraint failure", err)
	}
	count("SELECT count(*) FROM role_models WHERE project_id=1", 2)
	count("SELECT count(*) FROM reststubs WHERE project_id=1", 1)
	count("SELECT count(*) FROM grpc_stubs WHERE project_id=1", 1)
	count("SELECT count(*) FROM workspace_audit_events WHERE action='DELETE'", 0)
	exec("DROP TABLE hold_project")
	if err := s.DeleteMockAPI(ctx, 2, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMockAPI(ctx, 1, 1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	for _, table := range []string{"reststubs", "role_models", "grpc_protos", "grpc_stubs", "project_team_roles", "rest_request_logs", "workspace_invitations"} {
		count("SELECT count(*) FROM "+table+" WHERE project_id=1", 0)
	}
	count("SELECT count(*) FROM reststubs WHERE project_id=2", 1)
	count("SELECT count(*) FROM team_members WHERE user_id=2", 1)
	count("SELECT count(*) FROM workspace_audit_events WHERE entity_type='MOCK_API' AND entity_name='demo' AND action='DELETE' AND actor='manager'", 1)
	if err := s.DeleteMockAPI(ctx, 1, 2); err != nil {
		t.Fatal(err)
	}
}
