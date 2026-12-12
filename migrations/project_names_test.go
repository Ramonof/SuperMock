package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 1_initial.up.sql
var initialSchema string

//go:embed 3_rest_request_log.up.sql
var requestLogSchema string

//go:embed 9_rbac_and_project_uniqueness.up.sql
var projectNamesUp string

//go:embed 9_rbac_and_project_uniqueness.down.sql
var projectNamesDown string

func TestProjectNameScopeAndLegacyMemberships(t *testing.T) {
	tx := migrationTx(t, "supermock_membership_test")
	execSQL(t, tx, initialSchema)
	execSQL(t, tx, requestLogSchema)
	execSQL(t, tx, `INSERT INTO projects (name) VALUES ('a'), ('b');
		INSERT INTO users DEFAULT VALUES;
		INSERT INTO role_models(user_id,project_id,role) VALUES (1,1,'old'),(1,1,'old');
		INSERT INTO reststubs(project_id,name) VALUES(1,'same');
		INSERT INTO grpc_stubs(project_id,name) VALUES(1,'same');
		INSERT INTO grpc_protos(project_id,service_name) VALUES(1,'same')`)
	execSQL(t, tx, projectNamesUp)
	var username, role string
	var memberships int
	err := tx.QueryRow(`SELECT username,users.role,(SELECT count(*) FROM role_models WHERE user_id=1 AND project_id=1 AND role='user') FROM users WHERE id=1`).Scan(&username, &role, &memberships)
	if err != nil || username != "legacy-1" || role != "user" || memberships != 1 {
		t.Fatalf("legacy user = %q %q, memberships = %d, err = %v", username, role, memberships, err)
	}
	for table, col := range map[string]string{"reststubs": "name", "grpc_stubs": "name", "grpc_protos": "service_name"} {
		insert := "INSERT INTO " + table + "(project_id," + col + ") VALUES(2,'same')"
		execSQL(t, tx, insert)
		execSQL(t, tx, "SAVEPOINT check_unique")
		if _, err := tx.Exec(insert); err == nil {
			t.Fatalf("%s accepted a duplicate in one project", table)
		}
		execSQL(t, tx, "ROLLBACK TO SAVEPOINT check_unique")
		execSQL(t, tx, "DELETE FROM "+table+" WHERE project_id=2")
	}
	execSQL(t, tx, projectNamesDown)
	if _, err := tx.Exec("INSERT INTO reststubs(project_id,name) VALUES(2,'same')"); err == nil {
		t.Fatal("rollback did not restore global uniqueness")
	}
}
