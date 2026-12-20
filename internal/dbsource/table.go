package dbsource

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/lib/pq"
)

var ErrBindingConflict = errors.New("renaming the database source would create duplicate stub routes")

var ErrSourceExists = errors.New("database source already exists")

type Table struct {
	Driver       string `json:"driver,omitempty"`
	Name         string `json:"name"`
	ConnectionID string `json:"connectionId"`
	Schema       string `json:"schema"`
	Relation     string `json:"relation"`
}

// SharedTable is the recipient catalog entry. Connection settings remain owner-only.
type SharedTable struct {
	SourceProjectID int    `json:"sourceProjectId"`
	Name            string `json:"name"`
	Driver          string `json:"driver"`
}

func (t Table) Validate() error {
	if !ValidID(t.ConnectionID) {
		return errors.New("invalid database connection ID")
	}
	for _, name := range []string{t.Schema, t.Relation} {
		if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 64 || !utf8.ValidString(name) || strings.ContainsRune(name, 0) {
			return errors.New("provide a schema and table or view name of 1 to 64 characters")
		}
	}
	return nil
}

var ErrIdentifierLength = errors.New("PostgreSQL schema and relation names are limited to 63 bytes")

func (t Table) ValidateDriver(driver string) error {
	if driver == "postgresql" && (len(t.Schema) > 63 || len(t.Relation) > 63) {
		return ErrIdentifierLength
	}
	return nil
}

// Selection is produced by the data-source filter parser. Only bound values originate from requests.
type Selection struct {
	Empty  bool
	Clause string
	Args   []any
}

// BuildSelection receives the already quoted, authorized relation for same-source subqueries.
type BuildSelection func(driver, table string) Selection

func QuoteIdentifier(driver, name string) string {
	if driver == "sqlserver" {
		return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
	}
	if driver == "mysql" {
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	}
	return pq.QuoteIdentifier(name)
}
