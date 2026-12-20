package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 118_serving_hosts.up.sql
var servingHostUp string

//go:embed 118_serving_hosts.down.sql
var servingHostDown string

func TestServingHostWorkspaceMigration(t *testing.T) {
	tx := migrationTx(t, "host_migration_test")
	execSQL(t, tx, `CREATE SCHEMA personal_host;
 CREATE TABLE workspace_accounts(personal_schema text);
 INSERT INTO workspace_accounts VALUES(NULL),('personal_host');
 CREATE TABLE projects(id integer PRIMARY KEY);
 CREATE TABLE personal_host.projects(id integer PRIMARY KEY);
 INSERT INTO projects VALUES(1);
 INSERT INTO personal_host.projects VALUES(2)`)
	for range 2 {
		execSQL(t, tx, servingHostUp)
		execSQL(t, tx, `INSERT INTO project_serving_hosts VALUES(1,'a');
 INSERT INTO personal_host.project_serving_hosts VALUES(2,'b')`)
		execSQL(t, tx, servingHostDown)
	}
}
