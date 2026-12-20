package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 111_journal_client_ip.up.sql
var journalIPUp string

//go:embed 111_journal_client_ip.down.sql
var journalIPDown string

func TestJournalClientIPMigration(t *testing.T) {
	tx := migrationTx(t, "sm_journal_ip")
	execSQL(t, tx, `CREATE SCHEMA sm_ip_personal;
	CREATE TABLE workspace_accounts(personal_schema text);
	INSERT INTO workspace_accounts VALUES(NULL),('sm_ip_personal')`)
	prefixes := []string{"", "sm_ip_personal."}
	for _, prefix := range prefixes {
		execSQL(t, tx, "CREATE TABLE "+prefix+`project_journal_capture(id int, record_origin boolean);
		CREATE FUNCTION `+prefix+`record_project_resource_change() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RETURN NULL; END$$;
		CREATE TRIGGER audit_journal_settings AFTER UPDATE ON `+prefix+`project_journal_capture FOR EACH ROW EXECUTE FUNCTION `+prefix+`record_project_resource_change();
		INSERT INTO `+prefix+`project_journal_capture VALUES (1,true)`)
	}
	for i := 0; i < 2; i++ {
		execSQL(t, tx, journalIPUp)
		for _, prefix := range prefixes {
			var enabled, origin bool
			if err := tx.QueryRow("SELECT record_client_ip,record_origin FROM "+prefix+"project_journal_capture").Scan(&enabled, &origin); err != nil || enabled || !origin {
				t.Fatal(prefix, enabled, origin, err)
			}
			execSQL(t, tx, "UPDATE "+prefix+"project_journal_capture SET record_client_ip=true")
		}
		execSQL(t, tx, journalIPDown)
	}
}
