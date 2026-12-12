package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 32_journal_request_fields.up.sql
var journalFieldsUp string

//go:embed 32_journal_request_fields.down.sql
var journalFieldsDown string

//go:embed 33_journal_cookies.up.sql
var journalCookiesUp string

//go:embed 33_journal_cookies.down.sql
var journalCookiesDown string

//go:embed 34_journal_url.up.sql
var journalURLUp string

//go:embed 34_journal_url.down.sql
var journalURLDown string

//go:embed 35_journal_origin.up.sql
var journalOriginUp string

//go:embed 35_journal_origin.down.sql
var journalOriginDown string

func TestJournalOriginSettingIsIndependent(t *testing.T) {
	tx := migrationTx(t, "supermock_journal_origin")
	execSQL(t, tx, "CREATE TABLE project_journal_capture(project_id int PRIMARY KEY,record_url boolean); INSERT INTO project_journal_capture VALUES(1,true)")
	execSQL(t, tx, journalOriginUp)
	var ok bool
	if err := tx.QueryRow("SELECT record_url AND NOT record_origin FROM project_journal_capture").Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
	execSQL(t, tx, journalOriginDown)
	if err := tx.QueryRow("SELECT record_url FROM project_journal_capture").Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
}

func TestJournalURLRecordingStartsDisabled(t *testing.T) {
	tx := migrationTx(t, "supermock_journal_url")
	execSQL(t, tx, "CREATE TABLE project_journal_capture(project_id int PRIMARY KEY); INSERT INTO project_journal_capture VALUES(1)")
	execSQL(t, tx, journalURLUp)
	execSQL(t, tx, "INSERT INTO project_journal_capture(project_id) VALUES(2)")
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM project_journal_capture WHERE NOT record_url").Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	execSQL(t, tx, journalURLDown)
	if err := tx.QueryRow("SELECT count(*) FROM project_journal_capture").Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
}

func TestJournalCookieMigration(t *testing.T) {
	tx := migrationTx(t, "supermock_journal_cookie_settings")
	execSQL(t, tx, "CREATE TABLE project_journal_capture(project_id int PRIMARY KEY,header_names text[]); INSERT INTO project_journal_capture VALUES(1,ARRAY['X-Tag'])")
	execSQL(t, tx, journalCookiesUp)
	var ok bool
	if err := tx.QueryRow("SELECT cardinality(cookie_names)=0 FROM project_journal_capture").Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
	execSQL(t, tx, "UPDATE project_journal_capture SET cookie_names=ARRAY['tier']")
	execSQL(t, tx, journalCookiesDown)
	if err := tx.QueryRow("SELECT header_names=ARRAY['X-Tag'] FROM project_journal_capture").Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
}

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
