package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 113_mock_api_descriptions.up.sql
var descriptionsUp string

//go:embed 113_mock_api_descriptions.down.sql
var descriptionsDown string

func TestMockAPIDescriptionsMigration(t *testing.T) {
	tx := migrationTx(t, "sm_descriptions")
	execSQL(t, tx, `CREATE SCHEMA sm_desc_personal;
 CREATE TABLE workspace_accounts(personal_schema text);
 INSERT INTO workspace_accounts VALUES(NULL),('sm_desc_personal')`)
	schemas := []string{"", "sm_desc_personal."}
	for _, schema := range schemas {
		execSQL(t, tx, "CREATE TABLE "+schema+"projects(id int PRIMARY KEY); INSERT INTO "+schema+"projects VALUES(1),(2)")
	}
	for range 2 {
		execSQL(t, tx, descriptionsUp)
		for _, schema := range schemas {
			execSQL(t, tx, "INSERT INTO "+schema+"mock_api_descriptions VALUES(1,'one'),(2,'two'); DELETE FROM "+schema+"projects WHERE id=2")
			var value string
			if err := tx.QueryRow("SELECT string_agg(description,',') FROM " + schema + "mock_api_descriptions").Scan(&value); err != nil || value != "one" {
				t.Fatal(schema, value, err)
			}
			execSQL(t, tx, "INSERT INTO "+schema+"projects VALUES(2)")
		}
		execSQL(t, tx, descriptionsDown)
	}
}
