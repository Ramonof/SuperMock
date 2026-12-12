package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 36_journal_binary_bodies.up.sql
var journalBinaryUp string

//go:embed 36_journal_binary_bodies.down.sql
var journalBinaryDown string

func TestBinaryJournalMigrationPreservesTextAndStartsDisabled(t *testing.T) {
	tx := migrationTx(t, "supermock_journal_binary")
	execSQL(t, tx, "CREATE TABLE project_journal_capture(record_bodies boolean); INSERT INTO project_journal_capture VALUES(true); CREATE TABLE rest_request_logs(request_body text); INSERT INTO rest_request_logs VALUES('existing')")
	execSQL(t, tx, journalBinaryUp)
	var ok bool
	if err := tx.QueryRow("SELECT record_bodies AND NOT include_binary_bodies AND binary_body IS NULL AND request_body='existing' FROM project_journal_capture,rest_request_logs").Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
	execSQL(t, tx, "INSERT INTO rest_request_logs(binary_body) VALUES(decode('00ff','hex'))")
	execSQL(t, tx, journalBinaryDown)
	if err := tx.QueryRow("SELECT count(*)=2 AND max(request_body)='existing' FROM rest_request_logs").Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
}
