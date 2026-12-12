package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 32_journal_request_fields.up.sql
var journalFieldsUp string

//go:embed 32_journal_request_fields.down.sql
var journalFieldsDown string

func TestJournalFieldMigrationPreservesBodySettings(t *testing.T) {
	tx := migrationTx(t, "supermock_journal_field_settings")
	execSQL(t, tx, "CREATE TABLE projects(id int PRIMARY KEY); INSERT INTO projects VALUES(1),(2); CREATE TABLE rest_request_logs(id int); INSERT INTO rest_request_logs VALUES(1)")
	execSQL(t, tx, journalCaptureUp)
	execSQL(t, tx, "INSERT INTO project_journal_capture VALUES(1)")
	execSQL(t, tx, journalFieldsUp)
	var ok bool
	if err := tx.QueryRow("SELECT record_bodies AND cardinality(header_names)=0 AND cardinality(query_names)=0 FROM project_journal_capture WHERE project_id=1").Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
	execSQL(t, tx, "INSERT INTO project_journal_capture(project_id,record_bodies,header_names) VALUES(2,false,ARRAY['X-Trace'])")
	execSQL(t, tx, journalFieldsDown)
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM project_journal_capture WHERE project_id=2").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	execSQL(t, tx, journalFieldsUp)
	if err := tx.QueryRow("SELECT record_bodies FROM project_journal_capture WHERE project_id=1").Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
}
