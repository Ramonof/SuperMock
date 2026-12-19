package main

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/lib/pq"
)

func TestPersonalWorkspaceRollback(t *testing.T) {
	dsn := os.Getenv("SUPERMOCK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPERMOCK_TEST_DATABASE_URL for PostgreSQL integration")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if strings.Contains(dsn, "://") {
		parsed, err := pq.ParseURL(dsn)
		must(err)
		dsn = parsed
	}
	schema := fmt.Sprintf("workspace_migrations_%d", time.Now().UnixNano())
	dsn += " search_path=" + schema
	db, err := sql.Open("postgres", dsn)
	must(err)
	defer db.Close()
	exec := func(q string) { t.Helper(); _, err := db.Exec(q); must(err) }
	exec("CREATE SCHEMA " + schema)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	run := func(direction string) error { return runMigrations("../../migrations", "versions", direction, dsn) }
	must(run("up"))
	exec(`INSERT INTO workspace_accounts(user_id,username,personal_schema)
        VALUES(123,'detached','sm_personal_00000000000000000000000000000001')`)
	if err = run("down"); err == nil || !strings.Contains(err.Error(), "personal workspaces") {
		t.Fatal(err)
	}
	if err = run("up"); !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("refused rollback left migrations dirty: %v", err)
	}
	var intact bool
	must(db.QueryRow(`SELECT count(*)=1 FROM workspace_accounts WHERE username='detached'`).Scan(&intact))
	if !intact {
		t.Fatal("lost workspace")
	}
	exec("DELETE FROM workspace_accounts WHERE user_id=123")
	must(run("down"))
	must(run("up"))
}
