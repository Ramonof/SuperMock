package migrations

import (
	"database/sql"
	_ "embed"
	"os"
	"testing"

	_ "github.com/lib/pq"
)

func migrationTx(t *testing.T, schema string) *sql.Tx {
	t.Helper()
	dsn := os.Getenv("SUPERMOCK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPERMOCK_TEST_DATABASE_URL for PostgreSQL integration")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tx.Rollback() })
	execSQL(t, tx, "CREATE SCHEMA "+schema+"; SET LOCAL search_path TO "+schema)
	return tx
}

func execSQL(t *testing.T, tx *sql.Tx, statement string) {
	t.Helper()
	if _, err := tx.Exec(statement); err != nil {
		t.Fatal(err)
	}
}

//go:embed 8_created_at_timestamps.up.sql
var timestampUp string

//go:embed 8_created_at_timestamps.down.sql
var timestampDown string

func TestLegacyCreationTimesSurviveMigration(t *testing.T) {
	tx := migrationTx(t, "supermock_timestamp_test")
	tables := []string{"projects", "reststubs", "grpc_protos", "grpc_stubs"}
	for _, table := range tables {
		execSQL(t, tx, "CREATE TABLE "+table+"(id int, created_at text); INSERT INTO "+table+
			" VALUES (1,'2023-06-01T13:00:00+03:00'), (2,''), (3,NULL), (4,'legacy placeholder')")
	}
	execSQL(t, tx, timestampUp)
	for _, table := range tables {
		execSQL(t, tx, "INSERT INTO "+table+"(id) VALUES (5)")
		var intact bool
		err := tx.QueryRow("SELECT count(created_at)=5 AND bool_and(CASE WHEN id=1 THEN created_at='2023-06-01T10:00:00Z'::timestamptz ELSE created_at=now() END) FROM "+table).Scan(&intact)
		if err != nil || !intact {
			t.Fatalf("%s: preserved timestamps and defaults = %t, err = %v", table, intact, err)
		}
	}
	execSQL(t, tx, timestampDown)
	for _, table := range tables {
		var typ string
		if err := tx.QueryRow("SELECT pg_typeof(created_at)::text FROM "+table+" LIMIT 1").Scan(&typ); err != nil || typ != "text" {
			t.Fatalf("%s: type after rollback = %q, err = %v", table, typ, err)
		}
	}
}
