package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 61_mysql_connections.up.sql
var mysqlConnectionsUp string

//go:embed 61_mysql_connections.down.sql
var mysqlConnectionsDown string

func TestMySQLDriverMigrationPreservesConnections(t *testing.T) {
	tx := migrationTx(t, "mysql_connections_migration")
	execSQL(t, tx, "CREATE TABLE external_database_connections(driver text CHECK(driver='postgresql')); INSERT INTO external_database_connections VALUES('postgresql')")
	execSQL(t, tx, mysqlConnectionsUp)
	execSQL(t, tx, "INSERT INTO external_database_connections VALUES('mysql'); SAVEPOINT before_downgrade")
	if _, err := tx.Exec(mysqlConnectionsDown); err == nil {
		t.Fatal("downgraded while a MySQL connection was still configured")
	}
	execSQL(t, tx, "ROLLBACK TO SAVEPOINT before_downgrade")
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM external_database_connections").Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	execSQL(t, tx, "DELETE FROM external_database_connections WHERE driver='mysql'")
	execSQL(t, tx, mysqlConnectionsDown)
	if _, err := tx.Exec("INSERT INTO external_database_connections VALUES('mysql')"); err == nil {
		t.Fatal("previous driver constraint not restored")
	}
}
