package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 10_rest_stub_priority.up.sql
var priorityUp string

//go:embed 10_rest_stub_priority.down.sql
var priorityDown string

func TestPriorityMigrationKeepsOldRoutesAndDefault(t *testing.T) {
	tx := migrationTx(t, "supermock_priority_test")
	execSQL(t, tx, `CREATE TABLE reststubs(project_id int, path text, method text, query_params text);
		CREATE UNIQUE INDEX reststubs_project_route_unique ON reststubs(project_id,path,method,query_params);
		INSERT INTO reststubs VALUES (1,'/v1','GET','{}')`)
	execSQL(t, tx, priorityUp)
	var priority int
	if err := tx.QueryRow("SELECT priority FROM reststubs").Scan(&priority); err != nil || priority != 5 {
		t.Fatalf("legacy priority = %d, err = %v", priority, err)
	}
	execSQL(t, tx, "INSERT INTO reststubs VALUES (1,'/v1','GET','{}',1)")
	execSQL(t, tx, "SAVEPOINT before_duplicate")
	if _, err := tx.Exec("INSERT INTO reststubs(project_id,path,method,query_params) VALUES (1,'/v1','GET','{}')"); err == nil {
		t.Fatal("duplicate route with default priority accepted")
	}
	execSQL(t, tx, "ROLLBACK TO SAVEPOINT before_duplicate")
	execSQL(t, tx, "DELETE FROM reststubs WHERE priority = 1")
	execSQL(t, tx, priorityDown)
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM reststubs").Scan(&count); err != nil || count != 1 {
		t.Fatalf("remaining routes = %d, err = %v", count, err)
	}
}
