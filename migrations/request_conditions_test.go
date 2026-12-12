package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 11_rest_request_conditions.up.sql
var conditionsUp string

//go:embed 11_rest_request_conditions.down.sql
var conditionsDown string

func TestRequestConditionsMigrationDistinguishesRoutes(t *testing.T) {
	tx := migrationTx(t, "supermock_conditions_test")
	execSQL(t, tx, `CREATE TABLE reststubs(project_id int,path text,method text,query_params text,priority int);
	 CREATE UNIQUE INDEX reststubs_project_route_unique ON reststubs(project_id,path,method,query_params,priority);
	 INSERT INTO reststubs VALUES (1,'/same','GET','{}',5)`)
	execSQL(t, tx, conditionsUp)
	var kept bool
	if err := tx.QueryRow("SELECT request_conditions='{}'::jsonb FROM reststubs").Scan(&kept); err != nil || !kept {
		t.Fatalf("legacy route conditions: %v, %v", kept, err)
	}
	execSQL(t, tx, `INSERT INTO reststubs VALUES (1,'/same','GET','{}',5,'{"headers":{"X":{"equalTo":"A"}},"cookies":{"mode":{"absent":true}}}')`)
	execSQL(t, tx, "SAVEPOINT same_conditions")
	if _, err := tx.Exec(`INSERT INTO reststubs VALUES (1,'/same','GET','{}',5,'{"cookies":{"mode":{"absent":true}}, "headers":{"X":{"equalTo":"A"}}}')`); err == nil {
		t.Fatal("accepted duplicate conditions in different key order")
	}
	execSQL(t, tx, "ROLLBACK TO SAVEPOINT same_conditions")
	execSQL(t, tx, "DELETE FROM reststubs WHERE request_conditions <> '{}'::jsonb")
	execSQL(t, tx, conditionsDown)
}
