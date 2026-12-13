package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 63_csv_source_rename.up.sql
var csvRenameUp string

//go:embed 63_csv_source_rename.down.sql
var csvRenameDown string

func TestCSVShareMigrationRetainsExistingGrantsOnUpgradeAndDowngrade(t *testing.T) {
	tx := migrationTx(t, "csv_share_rename")
	execSQL(t, tx, `CREATE TABLE project_csv_sources(project_id int,name text,PRIMARY KEY(project_id,name));
        CREATE TABLE project_csv_source_shares(project_id int,name text,recipient_project_id int,FOREIGN KEY(project_id,name)
            REFERENCES project_csv_sources(project_id,name) ON DELETE CASCADE);
        INSERT INTO project_csv_sources VALUES (1,'stock'); INSERT INTO project_csv_source_shares VALUES(1,'stock',2)`)
	execSQL(t, tx, csvRenameUp)
	execSQL(t, tx, "UPDATE project_csv_sources SET name='inventory'")
	execSQL(t, tx, csvRenameDown)
	var name string
	if err := tx.QueryRow("SELECT name FROM project_csv_source_shares WHERE recipient_project_id=2").Scan(&name); err != nil || name != "inventory" {
		t.Fatal(name, err)
	}
	execSQL(t, tx, "SAVEPOINT renamed")
	if _, err := tx.Exec("UPDATE project_csv_sources SET name='again'"); err == nil {
		t.Fatal("downgrade did not restore previous update rule")
	}
	execSQL(t, tx, "ROLLBACK TO SAVEPOINT renamed; DELETE FROM project_csv_sources")
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM project_csv_source_shares").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
