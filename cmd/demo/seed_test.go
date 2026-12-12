package main

import (
	"context"
	"database/sql"
	"fmt"
	_ "github.com/lib/pq"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// Use a disposable PostgreSQL database. All changes are rolled back.
func TestDemoSeedTwice(t *testing.T) {
	dsn := os.Getenv("SUPERMOCK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPERMOCK_TEST_DATABASE_URL to run PostgreSQL integration test")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("CREATE SCHEMA supermock_seed_test; SET LOCAL search_path TO supermock_seed_test"); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(files, func(i, j int) bool {
		a, b := filepath.Base(files[i]), filepath.Base(files[j])
		ai, bi := 0, 0
		fmt.Sscanf(a, "%d", &ai)
		fmt.Sscanf(b, "%d", &bi)
		return ai < bi
	})
	run := func(file string) {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(string(data)); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
	}
	for _, file := range files {
		run(file)
	}
	for i := 0; i < 2; i++ {
		run("../../seeds/demo.sql")
		var count int
		if err := tx.QueryRow("SELECT count(*) FROM reststubs JOIN projects ON projects.id=reststubs.project_id WHERE projects.name='SuperMock Demo'").Scan(&count); err != nil || count != 5 {
			t.Fatalf("count=%d err=%v", count, err)
		}
	}
}
