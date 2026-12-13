package dbsource

import "testing"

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
