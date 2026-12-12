package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 30_project_delay.up.sql
var projectDelayUp string

//go:embed 30_project_delay.down.sql
var projectDelayDown string

func TestProjectDelayLifecycle(t *testing.T) {
	tx := migrationTx(t, "supermock_delay_test")
	execSQL(t, tx, "CREATE TABLE projects(id integer PRIMARY KEY); INSERT INTO projects VALUES (1),(2)")
	execSQL(t, tx, projectDelayUp)
	execSQL(t, tx, `INSERT INTO project_response_delays VALUES (1,'{"type":"fixed","milliseconds":10}'),(2,'{"type":"uniform","lower":1,"upper":10}'); DELETE FROM projects WHERE id=1`)
	var id int
	if err := tx.QueryRow("SELECT project_id FROM project_response_delays").Scan(&id); err != nil || id != 2 {
		t.Fatal(id, err)
	}
	execSQL(t, tx, projectDelayDown)
	execSQL(t, tx, projectDelayUp)
	if err := tx.QueryRow("SELECT count(*) FROM project_response_delays").Scan(&id); err != nil || id != 0 {
		t.Fatal(id, err)
	}
}
