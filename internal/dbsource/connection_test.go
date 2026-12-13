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
