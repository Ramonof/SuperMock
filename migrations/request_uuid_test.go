package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 108_request_uuid.up.sql
var requestUUIDUp string

//go:embed 108_request_uuid.down.sql
var requestUUIDDown string

func TestRequestUUIDUpgrade(t *testing.T) {
	tx := migrationTx(t, "sm_request_uuid")
	execSQL(t, tx, `CREATE SCHEMA sm_request_personal;
 CREATE TABLE workspace_accounts(personal_schema text);
 INSERT INTO workspace_accounts VALUES (NULL),('sm_request_personal');
 CREATE TABLE rest_request_logs(project_id int, id int);
 INSERT INTO rest_request_logs VALUES (1,11),(1,12);
 CREATE TABLE sm_request_personal.rest_request_logs AS TABLE rest_request_logs`)
	execSQL(t, tx, requestUUIDUp)
	for _, prefix := range []string{"", "sm_request_personal."} {
		execSQL(t, tx, "INSERT INTO "+prefix+"rest_request_logs(project_id,id) VALUES (1,13)")
		var n int
		if err := tx.QueryRow("SELECT count(DISTINCT request_uuid) FROM " + prefix + "rest_request_logs").Scan(&n); err != nil || n != 3 {
			t.Fatal(prefix, n, err)
		}
	}
	execSQL(t, tx, requestUUIDDown)
	for _, prefix := range []string{"", "sm_request_personal."} {
		var sum int
		if err := tx.QueryRow("SELECT sum(id) FROM " + prefix + "rest_request_logs").Scan(&sum); err != nil || sum != 36 {
			t.Fatal(prefix, sum, err)
		}
	}
}
