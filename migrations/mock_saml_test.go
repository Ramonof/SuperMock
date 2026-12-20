package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 117_mock_saml.up.sql
var mockSAMLUp string

//go:embed 117_mock_saml.down.sql
var mockSAMLDown string

func TestMockSAMLWorkspaceMigration(t *testing.T) {
	tx := migrationTx(t, "saml_migration_test")
	execSQL(t, tx, `CREATE SCHEMA personal_saml;
 CREATE TABLE workspace_accounts(personal_schema text);
 INSERT INTO workspace_accounts VALUES(NULL),('personal_saml');
 CREATE TABLE projects(id integer PRIMARY KEY);
 CREATE TABLE personal_saml.projects(id integer PRIMARY KEY);
 INSERT INTO projects VALUES(1);
 INSERT INTO personal_saml.projects VALUES(2)`)
	for range 2 {
		execSQL(t, tx, mockSAMLUp)
		execSQL(t, tx, `INSERT INTO project_mock_saml VALUES(1,'a');
 INSERT INTO personal_saml.project_mock_saml VALUES(2,'b')`)
		execSQL(t, tx, mockSAMLDown)
	}
}
