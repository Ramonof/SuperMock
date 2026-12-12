package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 31_journal_request_body.up.sql
var journalCaptureUp string

//go:embed 31_journal_request_body.down.sql
var journalCaptureDown string

func TestJournalCaptureMigration(t *testing.T) {
	tx := migrationTx(t, "supermock_journal_capture_test")
	execSQL(t, tx, "CREATE TABLE projects (id int PRIMARY KEY); INSERT INTO projects VALUES (1); CREATE TABLE rest_request_logs (id int); INSERT INTO rest_request_logs VALUES (1)")
	execSQL(t, tx, journalCaptureUp)
	var legacy bool
	if err := tx.QueryRow("SELECT request_body IS NULL AND NOT EXISTS (SELECT 1 FROM project_journal_capture) FROM rest_request_logs WHERE id=1").Scan(&legacy); err != nil || !legacy {
		t.Fatal(legacy, err)
	}
	execSQL(t, tx, "INSERT INTO project_journal_capture VALUES (1); DELETE FROM projects WHERE id=1")
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM project_journal_capture").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	execSQL(t, tx, journalCaptureDown)
	execSQL(t, tx, journalCaptureUp)
	if err := tx.QueryRow("SELECT count(*) FROM rest_request_logs WHERE id=1").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
