package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 115_wire_recording_events.up.sql
var wireEventsUp string

//go:embed 115_wire_recording_events.down.sql
var wireEventsDown string

func TestWireRecordingEventsMigration(t *testing.T) {
	tx := migrationTx(t, "sm_capture")
	execSQL(t, tx, `CREATE SCHEMA sm_capture_personal;
 CREATE TABLE workspace_accounts(personal_schema text);
 INSERT INTO workspace_accounts VALUES(NULL),('sm_capture_personal')`)
	schemas := []string{"", "sm_capture_personal."}
	for _, s := range schemas {
		execSQL(t, tx, "CREATE TABLE "+s+"wire_recording_captures(id int PRIMARY KEY); INSERT INTO "+s+"wire_recording_captures VALUES(1)")
	}
	for range 2 {
		execSQL(t, tx, wireEventsUp)
		for _, s := range schemas {
			var empty bool
			if err := tx.QueryRow("SELECT request_uuid IS NULL FROM " + s + "wire_recording_captures WHERE id=1").Scan(&empty); err != nil || !empty {
				t.Fatal(empty, err)
			}
			execSQL(t, tx, "UPDATE "+s+"wire_recording_captures SET request_uuid=gen_random_uuid()")
		}
		execSQL(t, tx, wireEventsDown)
	}
}
