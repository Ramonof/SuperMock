package dbsource

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var ErrSourceExists = errors.New("database source already exists")

type Table struct {
	Name         string `json:"name"`
	ConnectionID string `json:"connectionId"`
	Schema       string `json:"schema"`
	Relation     string `json:"relation"`
}

func (t Table) Validate() error {
	if !ValidID(t.ConnectionID) {
		return errors.New("invalid database connection ID")
	}
	for _, name := range []string{t.Schema, t.Relation} {
		if strings.TrimSpace(name) == "" || len(name) > 63 || !utf8.ValidString(name) || strings.ContainsRune(name, 0) {
			return errors.New("provide a PostgreSQL schema and table or view name of 1 to 63 bytes")
		}
	}
	return nil
}

// Selection is produced by the data-source filter parser. Only bound values originate from requests.
type Selection struct {
	Clause string
	Args   []any
}
