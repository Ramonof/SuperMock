package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 13_request_near_misses.up.sql
var nearMissesUp string

//go:embed 13_request_near_misses.down.sql
var nearMissesDown string

func TestNearMissMigrationPreservesOldJournal(t *testing.T) {
	tx := migrationTx(t, "supermock_near_misses_test")
	execSQL(t, tx, "CREATE TABLE rest_request_logs(id int); INSERT INTO rest_request_logs VALUES (1)")
	execSQL(t, tx, nearMissesUp)
	var legacy bool
	if err := tx.QueryRow("SELECT near_misses IS NULL FROM rest_request_logs WHERE id=1").Scan(&legacy); err != nil || !legacy {
		t.Fatal(legacy, err)
	}
	execSQL(t, tx, `INSERT INTO rest_request_logs VALUES(2,'[{"stub_id":42}]')`)
	execSQL(t, tx, nearMissesDown)
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM rest_request_logs").Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
}
