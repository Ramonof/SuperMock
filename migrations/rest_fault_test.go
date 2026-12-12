package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 27_rest_stub_fault.up.sql
var faultUp string

//go:embed 27_rest_stub_fault.down.sql
var faultDown string

func TestFaultMigrationPreservesLegacyStubs(t *testing.T) {
	tx := migrationTx(t, "supermock_fault_test")
	execSQL(t, tx, "CREATE TABLE reststubs(id int); INSERT INTO reststubs VALUES (1)")
	execSQL(t, tx, faultUp)
	var value string
	if err := tx.QueryRow("SELECT fault FROM reststubs WHERE id=1").Scan(&value); err != nil || value != "" {
		t.Fatalf("legacy fault %q: %v", value, err)
	}
	execSQL(t, tx, "UPDATE reststubs SET fault='CONNECTION_RESET_BY_PEER'; SAVEPOINT invalid_fault")
	if _, err := tx.Exec("UPDATE reststubs SET fault='unknown'"); err == nil {
		t.Fatal("database accepted unknown fault")
	}
	execSQL(t, tx, "ROLLBACK TO invalid_fault")
	execSQL(t, tx, faultDown)
	var id int
	if err := tx.QueryRow("SELECT * FROM reststubs").Scan(&id); err != nil || id != 1 {
		t.Fatalf("after downgrade: %d, %v", id, err)
	}
}
