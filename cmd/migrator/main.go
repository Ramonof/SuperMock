package main

import (
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

func main() {
	path := flag.String("migrations-path", "", "directory containing SQL migrations")
	table := flag.String("migrations-table", postgres.DefaultMigrationsTable, "name of migrations table")
	direction := flag.String("direction", "up", "migration direction (up or down)")
	flag.Parse()
	err := runMigrations(*path, *table, *direction, databaseURL())
	switch {
	case errors.Is(err, migrate.ErrNoChange):
		fmt.Println("no migrations to apply")
	case err != nil:
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runMigrations(path, table, direction, dsn string) error {
	if direction != "up" && direction != "down" {
		return fmt.Errorf("unknown migration direction %q (expected up or down)", direction)
	}
	if path == "" {
		return errors.New("migrations-path is required")
	}
	files, err := iofs.New(os.DirFS(path), ".")
	if err != nil {
		return err
	}
	defer files.Close()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	driver, err := postgres.WithInstance(db, &postgres.Config{MigrationsTable: table})
	if err != nil {
		return err
	}
	defer driver.Close()
	runner, err := migrate.NewWithInstance("iofs", files, "postgres", driver)
	if err != nil {
		return err
	}
	if direction == "down" {
		// Check before migrate marks the version dirty. The SQL migration
		// also guards against an account being transferred after this check.
		version, _, err := runner.Version()
		if err != nil && !errors.Is(err, migrate.ErrNilVersion) {
			return err
		}
		if err == nil && version >= 103 {
			var active bool
			if err = db.QueryRow(`SELECT EXISTS(SELECT 1 FROM workspace_accounts WHERE personal_schema IS NOT NULL)`).Scan(&active); err != nil {
				return err
			}
			if active {
				return errors.New("cannot roll back while personal workspaces exist")
			}
		}
		return runner.Down()
	}
	return runner.Up()
}

func databaseURL() string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(env("DB_USER", "postgres_user"), os.Getenv("DB_PASSWORD")),
		Host:     net.JoinHostPort(env("DB_HOST_LOCAL", "localhost"), env("DB_PORT", "5432")),
		Path:     "/" + env("DB_NAME", "postgres_db"),
		RawQuery: "sslmode=disable",
	}
	return u.String()
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
