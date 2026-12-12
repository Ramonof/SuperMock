package main

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/lib/pq"
)

func TestDatabaseURLPreservesConnectionSettings(t *testing.T) {
	for key, value := range map[string]string{
		"DB_HOST_LOCAL": "::1", "DB_PORT": "6543", "DB_USER": "user@local",
		"DB_PASSWORD": " example:/@ & ", "DB_NAME": "project #1",
	} {
		t.Setenv(key, value)
	}
	u, err := url.Parse(databaseURL())
	if err != nil {
		t.Fatal(err)
	}
	password, ok := u.User.Password()
	if !ok || password != os.Getenv("DB_PASSWORD") || u.User.Username() != "user@local" ||
		u.Hostname() != "::1" || u.Port() != "6543" || u.Path != "/project #1" || u.Query().Get("sslmode") != "disable" {
		t.Fatal("database URL lost a connection setting")
	}
}

func TestUnknownMigrationDirectionRejectedBeforeOpeningDatabase(t *testing.T) {
	if err := runMigrations(t.TempDir(), "versions", "upp", "invalid"); err == nil || !strings.Contains(err.Error(), "direction") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMigrationsTrackConfiguredTableAndCanBeRetried(t *testing.T) {
	dsn := os.Getenv("SUPERMOCK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPERMOCK_TEST_DATABASE_URL for PostgreSQL integration")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	table := fmt.Sprintf("test_versions_%d", time.Now().UnixNano())
	dir := filepath.Join(t.TempDir(), "migration files #1")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, direction := range []string{"up", "down"} {
		if err := os.WriteFile(filepath.Join(dir, "1_sample."+direction+".sql"), []byte("SELECT 1;"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		if _, err := db.Exec("DROP TABLE IF EXISTS " + pq.QuoteIdentifier(table)); err != nil {
			t.Error(err)
		}
	}()
	if err := runMigrations(dir, table, "up", dsn); err != nil {
		t.Fatal(err)
	}
	var version int
	var dirty bool
	if err := db.QueryRow("SELECT version, dirty FROM "+pq.QuoteIdentifier(table)).Scan(&version, &dirty); err != nil || version != 1 || dirty {
		t.Fatalf("version=%d dirty=%t error=%v", version, dirty, err)
	}
	if err := runMigrations(dir, table, "up", dsn); !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("second up: %v", err)
	}
	if err := runMigrations(dir, table, "down", dsn); err != nil {
		t.Fatal(err)
	}
	if err := runMigrations(dir, table, "down", dsn); !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("second down: %v", err)
	}
}
