package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 29_rest_rate_limits.up.sql
var rateLimitsUp string

//go:embed 29_rest_rate_limits.down.sql
var rateLimitsDown string

func TestRateLimitRefillBurstAndProjectIsolation(t *testing.T) {
	tx := migrationTx(t, "supermock_rate_limits")
	execSQL(t, tx, "CREATE TABLE projects(id int PRIMARY KEY); CREATE TABLE reststubs(project_id int); INSERT INTO projects VALUES(1),(2); INSERT INTO reststubs VALUES(1)")
	execSQL(t, tx, rateLimitsUp)
	execSQL(t, tx, `INSERT INTO rest_rate_limits(project_id,name,rate,unit,burst,is_default) VALUES(1,'shared',2,'hours',1,true),(2,'shared',2,'hours',1,true);
		UPDATE reststubs SET rate_limit_name='shared'`)
	take := func(project int, name any) int {
		t.Helper()
		var retry int
		if err := tx.QueryRow("SELECT take_rest_rate_limit($1,$2)", project, name).Scan(&retry); err != nil {
			t.Fatal(err)
		}
		return retry
	}
	if take(1, nil) != 0 || take(1, "shared") != 0 || take(1, nil) != 1800 || take(2, nil) != 0 {
		t.Fatal("unexpected initial burst, retry time or project scope")
	}
	execSQL(t, tx, "UPDATE rest_rate_limits SET sampled_at=clock_timestamp()-interval '1 day' WHERE project_id=1")
	if take(1, nil) != 0 || take(1, nil) != 0 || take(1, nil) != 1800 {
		t.Fatal("refill did not stop at burst capacity")
	}
	execSQL(t, tx, "DELETE FROM rest_rate_limits WHERE project_id=1")
	var cleared bool
	if err := tx.QueryRow("SELECT rate_limit_name IS NULL FROM reststubs WHERE project_id=1").Scan(&cleared); err != nil || !cleared || take(1, nil) != 0 {
		t.Fatal(cleared, err)
	}
	execSQL(t, tx, rateLimitsDown)
	execSQL(t, tx, rateLimitsUp)
}
