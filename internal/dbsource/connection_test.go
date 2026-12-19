package dbsource

import (
	"strings"
	"testing"
)

func TestConnectionValidatesDestinationAndTLS(t *testing.T) {
	c := Config{Name: "inventory", Driver: "postgresql", Host: "db.example", Port: 5432, Database: "stock", Username: "reader"}
	if err := c.Validate(); err != nil || c.SSLMode != "verify-full" {
		t.Fatal(c.SSLMode, err)
	}
	for _, host := range []string{"localhost", "127.0.0.1", "::1", "db.example."} {
		c.Host = host
		if err := c.Validate(); err != nil {
			t.Fatal(host, err)
		}
	}
	for _, host := range []string{"", "/tmp/db", "alice@db", "db:5432", "a..b", "db?x=y", "-db"} {
		c.Host = host
		if c.Validate() == nil {
			t.Fatal(host)
		}
	}
}

func TestMySQLDestinationAndIdentifierLimits(t *testing.T) {
	pg := Config{Driver: "postgresql", Name: "stock", Host: "example.test", Port: 3306, Database: "inventory", Username: "reader"}
	my := pg
	my.Driver = "mysql"
	if err := my.Validate(); err != nil || my.SSLMode != "verify-full" {
		t.Fatal(my.SSLMode, err)
	}
	pg.SSLMode = my.SSLMode
	if my.SameDestination(pg) {
		t.Fatal("cannot reuse a password across engines")
	}
	table := Table{ConnectionID: "f3ce7840-50b6-48d4-ba16-1533aa79cda2", Schema: "stock", Relation: strings.Repeat("箱", 64)}
	if table.Validate() != nil || table.ValidateDriver("mysql") != nil || table.ValidateDriver("postgresql") == nil {
		t.Fatal("driver-specific identifier limits")
	}
	table.Relation += "x"
	if table.Validate() == nil {
		t.Fatal("accepted 65 characters")
	}
}

func TestSQLServerConnectionAndQuoting(t *testing.T) {
	cfg := Config{Driver: "sqlserver", Name: "stock", Host: "db.example", Port: 1433, Database: "a;encrypt=disable", Username: "test@domain"}
	if err := cfg.Validate(); err != nil || cfg.SSLMode != "verify-full" {
		t.Fatal(err)
	}
	db, err := cfg.Open("p@ss;word?/+")
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if QuoteIdentifier("sqlserver", "x]y") != "[x]]y]" {
		t.Fatal("SQL Server quoting")
	}
}

func TestOracleServiceAndPrivileges(t *testing.T) {
	c := Config{Driver: "oracle", Name: "stock", Host: "db.example", Port: 1521, Database: "FREEPDB1.example.org", Username: "reader"}
	if err := c.Validate(); err != nil || c.SSLMode != "verify-full" {
		t.Fatal(c, err)
	}
	db, err := c.Open("p@ss?/#")
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	for _, bad := range []string{"svc/other", "svc?ssl=false", "(SERVICE_NAME=svc)", "a b"} {
		c.Database = bad
		if c.Validate() == nil {
			t.Fatal(bad)
		}
	}
	c.Database, c.Username = "FREEPDB1", "sys"
	if c.Validate() == nil {
		t.Fatal("driver automatically elevates SYS to SYSDBA")
	}
}
