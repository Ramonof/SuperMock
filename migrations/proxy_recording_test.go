package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 37_proxy_recording.up.sql
var recordingUp string

//go:embed 37_proxy_recording.down.sql
var recordingDown string

func TestRecordingSessionMigration(t *testing.T) {
	tx := migrationTx(t, "supermock_proxy_recording")
	execSQL(t, tx, "CREATE TABLE projects(id int PRIMARY KEY); INSERT INTO projects VALUES(1)")
	execSQL(t, tx, recordingUp)
	execSQL(t, tx, "INSERT INTO project_proxy_recording(project_id,target) VALUES(1,'http://upstream'); DELETE FROM projects WHERE id=1")
	var empty bool
	if err := tx.QueryRow("SELECT count(*)=0 FROM project_proxy_recording").Scan(&empty); err != nil || !empty {
		t.Fatal(empty, err)
	}
	execSQL(t, tx, recordingDown)
	execSQL(t, tx, recordingUp)
}
