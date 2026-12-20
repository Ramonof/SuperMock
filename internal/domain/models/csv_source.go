package models

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const MaxCSVBytes = 2 << 20

var csvSourceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

func ValidCSVSourceName(name string) bool { return csvSourceName.MatchString(name) }

type CSVSourceChange struct {
	Name     *string        `json:"name"`
	Contents *string        `json:"contents"`
	Types    CSVColumnTypes `json:"column_types"`
}

var ErrCSVNameConflict = errors.New("CSV source name already exists")
var ErrCSVBindingConflict = errors.New("renaming the CSV source would create duplicate stub routes")

type CSVSourceInfo struct {
	SourceProjectID int            `json:"sourceProjectId,omitempty"`
	Name            string         `json:"name"`
	Columns         []string       `json:"columns"`
	RowCount        int            `json:"row_count"`
	ColumnTypes     CSVColumnTypes `json:"column_types,omitempty"`
}

type CSVTable struct {
	sourceColumns []string
	jsonRows      bool
	Columns       []string
	Rows          [][]string
	typed         map[int]*csvTypedColumn
}

// WithSourceHeaders exposes a WireMock manifest's exact names to templates
// and quoted identifiers. Server tables keep their historical lower-case keys.
func (t CSVTable) WithSourceHeaders() CSVTable {
	if t.sourceColumns != nil {
		t.Columns = t.sourceColumns
	}
	return t
}

// ColumnIndex receives an already folded name for unquoted SQL identifiers.
// Only parsed CSVs have source headers. Preserve database snapshot keys as-is.
func (t CSVTable) ColumnIndex(name string, exact bool) int {
	if i := slices.Index(t.Columns, name); i >= 0 || t.sourceColumns == nil {
		return i
	}
	if exact {
		return slices.Index(t.sourceColumns, name)
	}
	for i, key := range t.Columns {
		if strings.ToLower(strings.TrimSpace(key)) == name {
			return i
		}
	}
	return -1
}

type CSVBinding struct {
	Kind            string `json:"kind,omitempty"`
	SourceProjectID int    `json:"sourceProjectId,omitempty"`
	Name            string `json:"name"`
	Where           string `json:"where,omitempty"`
	AllowEmpty      bool   `json:"allowEmpty,omitempty"`
}

func (s RestStub) CSVBinding() *CSVBinding {
	if s.RequestConditions == nil {
		return nil
	}
	return s.RequestConditions.DataSource
}

func ParseCSVTable(data string) (CSVTable, error) {
	var table CSVTable
	if len(data) > MaxCSVBytes || !utf8.ValidString(data) || strings.ContainsRune(data, 0) {
		return table, errors.New("CSV must be UTF-8 text of at most 2 MiB without NUL characters")
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(data, "\uFEFF")))
	columns, err := r.Read()
	if err != nil || len(columns) > 128 {
		return table, errors.New("CSV requires a header with 1 to 128 columns")
	}
	table.sourceColumns = slices.Clone(columns)
	seen := map[string]bool{}
	for i, name := range columns {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" || utf8.RuneCountInString(key) > 128 || seen[key] {
			return table, errors.New("CSV column names must be nonempty, unique and at most 128 characters")
		}
		seen[key] = true
		columns[i] = key
	}
	table.Columns = columns
	for {
		row, err := r.Read()
		if err == io.EOF {
			return table, nil
		}
		if err != nil {
			return table, fmt.Errorf("CSV row %d: %w", len(table.Rows)+2, err)
		}
		if len(table.Rows) >= 10000 {
			return table, errors.New("CSV exceeds 10000 data rows")
		}
		table.Rows = append(table.Rows, row)
	}
}
