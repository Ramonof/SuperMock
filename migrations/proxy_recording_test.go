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

//go:embed 83_proxy_duplicate_policy.up.sql
var policyUp string

//go:embed 83_proxy_duplicate_policy.down.sql
var policyDown string

func TestRecordingPolicyPreservesActiveSessions(t *testing.T) {
	tx := migrationTx(t, "supermock_proxy_policy")
	execSQL(t, tx, "CREATE TABLE projects(id int PRIMARY KEY); INSERT INTO projects VALUES(1)")
	execSQL(t, tx, recordingUp)
	execSQL(t, tx, "INSERT INTO project_proxy_recording(project_id,target) VALUES(1,'http://upstream')")
	execSQL(t, tx, policyUp)
	var legacy bool
	if err := tx.QueryRow("SELECT duplicate_policy='' FROM project_proxy_recording WHERE project_id=1").Scan(&legacy); err != nil || !legacy {
		t.Fatal(legacy, err)
	}
	execSQL(t, tx, "UPDATE project_proxy_recording SET duplicate_policy='create_scenarios'")
	execSQL(t, tx, policyDown)
	var target string
	if err := tx.QueryRow("SELECT target FROM project_proxy_recording WHERE project_id=1").Scan(&target); err != nil || target != "http://upstream" {
		t.Fatal(target, err)
	}
	execSQL(t, tx, policyUp)
}

//go:embed 85_proxy_recording_rules.up.sql
var recordingRulesUp string

//go:embed 85_proxy_recording_rules.down.sql
var recordingRulesDown string

func TestRecordingRulesPreserveExistingSessions(t *testing.T) {
	tx := migrationTx(t, "supermock_proxy_rules")
	execSQL(t, tx, "CREATE TABLE projects(id int PRIMARY KEY); INSERT INTO projects VALUES(1)")
	execSQL(t, tx, recordingUp)
	execSQL(t, tx, policyUp)
	execSQL(t, tx, "INSERT INTO project_proxy_recording(project_id,target,duplicate_policy) VALUES(1,'http://origin','ignore')")
	execSQL(t, tx, recordingRulesUp)
	var empty bool
	if err := tx.QueryRow("SELECT transformation_rules='' FROM project_proxy_recording").Scan(&empty); err != nil || !empty {
		t.Fatal(empty, err)
	}
	execSQL(t, tx, `UPDATE project_proxy_recording SET transformation_rules='[{"template":{"request":{"method":"POST"}}}]'`)
	execSQL(t, tx, recordingRulesDown)
	var policy string
	if err := tx.QueryRow("SELECT duplicate_policy FROM project_proxy_recording WHERE project_id=1").Scan(&policy); err != nil || policy != "ignore" {
		t.Fatal(policy, err)
	}
	execSQL(t, tx, recordingRulesUp)
}
