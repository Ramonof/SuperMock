package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 116_journal_responses.up.sql
var journalResponsesUp string

//go:embed 116_journal_responses.down.sql
var journalResponsesDown string

func TestJournalResponsesMigration(t *testing.T) {
	tx := migrationTx(t, "sm_journal_responses")
	execSQL(t, tx, `CREATE SCHEMA sm_resp_personal;
	CREATE TABLE workspace_accounts(personal_schema text);
	INSERT INTO workspace_accounts VALUES(NULL),('sm_resp_personal')`)
	prefixes := []string{"", "sm_resp_personal."}
	for _, prefix := range prefixes {
		execSQL(t, tx, "CREATE TABLE "+prefix+`rest_request_logs(id int); INSERT INTO `+prefix+`rest_request_logs VALUES (1); CREATE TABLE `+prefix+`project_journal_capture(id int, record_origin boolean);
		CREATE FUNCTION `+prefix+`record_project_resource_change() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RETURN NULL; END$$;
		CREATE TRIGGER audit_journal_settings AFTER UPDATE ON `+prefix+`project_journal_capture FOR EACH ROW EXECUTE FUNCTION `+prefix+`record_project_resource_change();
		INSERT INTO `+prefix+`project_journal_capture VALUES (1,true)`)
	}
	for i := 0; i < 2; i++ {
		execSQL(t, tx, journalResponsesUp)
		for _, prefix := range prefixes {
			var empty bool
			if err := tx.QueryRow("SELECT recorded_response IS NULL FROM " + prefix + "rest_request_logs").Scan(&empty); err != nil || !empty {
				t.Fatal(prefix, empty, err)
			}
			var enabled, origin bool
			if err := tx.QueryRow("SELECT record_responses,record_origin FROM "+prefix+"project_journal_capture").Scan(&enabled, &origin); err != nil || enabled || !origin {
				t.Fatal(prefix, enabled, origin, err)
			}
			execSQL(t, tx, "UPDATE "+prefix+"project_journal_capture SET record_responses=true")
		}
		execSQL(t, tx, journalResponsesDown)
	}
}
