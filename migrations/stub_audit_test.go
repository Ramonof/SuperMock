package migrations

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestStubAuditMigration(t *testing.T) {
	tx := migrationTx(t, "supermock_stub_audit")
	for version := 1; version <= 43; version++ {
		files, err := filepath.Glob(fmt.Sprintf("%d_*.up.sql", version))
		if err != nil || len(files) != 1 {
			t.Fatalf("migration %d: %v, %v", version, files, err)
		}
		body, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		execSQL(t, tx, string(body))
	}
	execSQL(t, tx, `INSERT INTO projects(name) VALUES('one'),('two');
		SET LOCAL supermock.audit_actor='alice';
		INSERT INTO reststubs(project_id,name,path,method) VALUES(1,'first','/a','GET');
		UPDATE reststubs SET response_sequence_index=1;
		UPDATE reststubs SET name=name, response_sequence_index=2;
		UPDATE reststubs SET response_body='new body', name='renamed';
		SAVEPOINT before_import;
		INSERT INTO reststubs(project_id,name,path,method) VALUES(1,'batch','/b','GET');
		ROLLBACK TO before_import;
		UPDATE reststubs SET project_id=2;
		DELETE FROM reststubs;
		INSERT INTO grpc_stubs(project_id,name,path) VALUES(2,'grpc','test.Call');
		UPDATE grpc_stubs SET response_template=true;
		DELETE FROM grpc_stubs;
		DELETE FROM projects WHERE id=2`)
	var got string
	err := tx.QueryRow(`SELECT string_agg(concat_ws(':',project_id,protocol,stub_name,action,array_to_string(changed_fields,','),actor), E'\n' ORDER BY id) FROM stub_audit_events`).Scan(&got)
	want := "1:REST:first:created::alice\n1:REST:renamed:updated:name,response_body:alice\n1:REST:renamed:deleted::alice\n2:REST:renamed:created::alice\n2:REST:renamed:deleted::alice\n2:gRPC:grpc:created::alice\n2:gRPC:grpc:updated:response_template:alice\n2:gRPC:grpc:deleted::alice"
	if err != nil || got != want {
		t.Fatalf("audit history:\n%s\n%v", got, err)
	}
	down, err := os.ReadFile("43_stub_audit_events.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	execSQL(t, tx, string(down))
	execSQL(t, tx, "INSERT INTO grpc_stubs(project_id,name) VALUES(1,'after rollback')")
}
