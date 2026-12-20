package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 110_openapi_portal_oidc.up.sql
var portalUp string

//go:embed 110_openapi_portal_oidc.down.sql
var portalDown string

func TestOpenAPIPortalMigration(t *testing.T) {
	tx := migrationTx(t, "sm_portal")
	execSQL(t, tx, `CREATE SCHEMA sm_portal_personal;
 CREATE TABLE workspace_accounts(personal_schema text);
 INSERT INTO workspace_accounts VALUES (NULL),('sm_portal_personal');`)
	for _, prefix := range []string{"", "sm_portal_personal."} {
		execSQL(t, tx, "CREATE TABLE "+prefix+`project_openapi_contracts(id int, public_documentation boolean, revision int DEFAULT 2);
 CREATE FUNCTION `+prefix+`record_project_resource_change() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RETURN NULL; END$$;
 CREATE TRIGGER audit_openapi_contract AFTER UPDATE ON `+prefix+`project_openapi_contracts FOR EACH ROW EXECUTE FUNCTION `+prefix+`record_project_resource_change();
 INSERT INTO `+prefix+`project_openapi_contracts VALUES (1,true,1),(2,true,1),(3,false,1)`)
	}
	execSQL(t, tx, portalUp)
	for _, prefix := range []string{"", "sm_portal_personal."} {
		execSQL(t, tx, "UPDATE "+prefix+"project_openapi_contracts SET portal_oidc=true WHERE id=2")
	}
	execSQL(t, tx, portalDown)
	for _, prefix := range []string{"", "sm_portal_personal."} {
		var count int
		if err := tx.QueryRow("SELECT count(*) FROM " + prefix + "project_openapi_contracts WHERE (id,public_documentation,revision) IN ((1,true,1),(2,false,2),(3,false,1))").Scan(&count); err != nil || count != 3 {
			t.Fatal(prefix, count, err)
		}
	}
}
