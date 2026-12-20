package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 114_wire_recordings.up.sql
var wireRecordingUp string

//go:embed 114_wire_recordings.down.sql
var wireRecordingDown string

func TestWireRecordingMigration(t *testing.T) {
	tx := migrationTx(t, "sm_rec")
	execSQL(t, tx, `CREATE SCHEMA sm_rec_personal;
 CREATE TABLE workspace_accounts(personal_schema text);
 INSERT INTO workspace_accounts VALUES(NULL),('sm_rec_personal')`)
	schemas := []string{"", "sm_rec_personal."}
	for _, s := range schemas {
		execSQL(t, tx, "CREATE TABLE "+s+"project_proxy_recording(session_id bigint UNIQUE); INSERT INTO "+s+"project_proxy_recording VALUES(1)")
	}
	for range 2 {
		execSQL(t, tx, wireRecordingUp)
		for _, s := range schemas {
			var old string
			if err := tx.QueryRow("SELECT wire_options FROM " + s + "project_proxy_recording").Scan(&old); err != nil || old != "" {
				t.Fatal(old, err)
			}
			execSQL(t, tx, "INSERT INTO "+s+"wire_recording_captures(session_id,mapping) VALUES(1,'{}'); DELETE FROM "+s+"project_proxy_recording; INSERT INTO "+s+"project_proxy_recording(session_id) VALUES(1)")
			var left int
			if err := tx.QueryRow("SELECT count(*) FROM " + s + "wire_recording_captures").Scan(&left); err != nil || left != 0 {
				t.Fatal(left, err)
			}
		}
		execSQL(t, tx, wireRecordingDown)
	}
}
