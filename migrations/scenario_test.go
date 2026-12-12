package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 12_rest_scenarios.up.sql
var scenarioUp string

//go:embed 12_rest_scenarios.down.sql
var scenarioDown string

func TestScenarioLifecycleFollowsProjectStubs(t *testing.T) {
	tx := migrationTx(t, "supermock_scenario_test")
	execSQL(t, tx, `CREATE TABLE projects(id int PRIMARY KEY);
		CREATE TABLE reststubs(id int PRIMARY KEY, project_id int, request_conditions jsonb);
		INSERT INTO projects VALUES (1),(2);
		INSERT INTO reststubs VALUES(1,1,'{"scenario":{"name":"Cart"}}'), (2,1,'{}')`)
	execSQL(t, tx, scenarioUp)
	check := func(project int, name, state string, count int) {
		t.Helper()
		var got string
		var n int
		err := tx.QueryRow("SELECT state,stub_count FROM rest_scenarios WHERE project_id=$1 AND name=$2", project, name).Scan(&got, &n)
		if err != nil || got != state || n != count {
			t.Fatalf("%d/%s: %s, %d, %v", project, name, got, n, err)
		}
	}
	check(1, "Cart", "Started", 1)
	execSQL(t, tx, `UPDATE rest_scenarios SET state='Full';
		UPDATE reststubs SET request_conditions='{"scenario":{"name":"Cart","requiredState":"Full"}}' WHERE id=1;
		UPDATE reststubs SET request_conditions='{"scenario":{"name":"Cart"}}' WHERE id=2;
		INSERT INTO reststubs VALUES (3,2,'{"scenario":{"name":"Cart"}}')`)
	check(1, "Cart", "Full", 2)
	check(2, "Cart", "Started", 1)
	execSQL(t, tx, `UPDATE reststubs SET request_conditions='{"scenario":{"name":"Other"}}' WHERE id=2`)
	check(1, "Cart", "Full", 1)
	check(1, "Other", "Started", 1)
	execSQL(t, tx, `DELETE FROM reststubs WHERE id=1; INSERT INTO reststubs VALUES (4,1,'{"scenario":{"name":"Cart"}}')`)
	check(1, "Cart", "Started", 1)
	execSQL(t, tx, "DELETE FROM reststubs")
	execSQL(t, tx, scenarioDown)
}
