package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 109_openapi_validation_none.up.sql
var noneUp string

//go:embed 109_openapi_validation_none.down.sql
var noneDown string

func TestOpenAPINoneMigration(t *testing.T) {
	tx := migrationTx(t, "sm_validation_none")
	execSQL(t, tx, `CREATE SCHEMA sm_none_user;
 CREATE TABLE workspace_accounts(personal_schema text);
 INSERT INTO workspace_accounts VALUES (NULL),('sm_none_user');
 CREATE TABLE project_openapi_contracts(mode text CHECK (mode IN ('hard','soft','hard-spec')), revision int DEFAULT 2);
 CREATE TABLE sm_none_user.project_openapi_contracts (LIKE project_openapi_contracts INCLUDING ALL);`)
	execSQL(t, tx, noneUp)
	for _, prefix := range []string{"", "sm_none_user."} {
		execSQL(t, tx, "INSERT INTO "+prefix+"project_openapi_contracts VALUES ('none',1),('hard-spec',1)")
	}
	execSQL(t, tx, noneDown)
	for _, prefix := range []string{"", "sm_none_user."} {
		var count int
		if err := tx.QueryRow("SELECT count(*) FROM " + prefix + "project_openapi_contracts WHERE (mode,revision) IN (('soft',2),('hard-spec',1))").Scan(&count); err != nil || count != 2 {
			t.Fatal(prefix, count, err)
		}
	}
}
