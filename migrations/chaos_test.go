package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 28_project_chaos.up.sql
var chaosUp string

//go:embed 28_project_chaos.down.sql
var chaosDown string

func TestChaosSettingsProjectLifecycle(t *testing.T) {
	tx := migrationTx(t, "supermock_project_chaos_test")
	execSQL(t, tx, "CREATE TABLE projects (id integer PRIMARY KEY); INSERT INTO projects VALUES (1),(2)")
	execSQL(t, tx, chaosUp)
	execSQL(t, tx, `INSERT INTO project_chaos VALUES (1,'{"enabled":true}'),(2,'{}'); DELETE FROM projects WHERE id=1`)
	var remaining int
	if err := tx.QueryRow("SELECT project_id FROM project_chaos").Scan(&remaining); err != nil || remaining != 2 {
		t.Fatal(remaining, err)
	}
	execSQL(t, tx, chaosDown)
	execSQL(t, tx, chaosUp)
	if err := tx.QueryRow("SELECT count(*) FROM project_chaos").Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal(remaining, err)
	}
}
