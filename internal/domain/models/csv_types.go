package models

import (
	"SuperStub/internal/domain/models/datelocale"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

type CSVColumnType struct {
	Type   string `json:"type"`
	Format string `json:"format,omitempty"`
	Locale string `json:"locale,omitempty"`
}
type CSVColumnTypes map[string]CSVColumnType

var ErrInvalidCSVSource = errors.New("invalid CSV source")

type CSVSourceData struct {
	Contents    string
	ColumnTypes CSVColumnTypes
}

type csvTypedColumn struct {
	CSVColumnType
	pattern *datePattern
	values  map[string]CSVValue
}

// Raw text is kept in the CSV download. The parsed representation is shared
// by filtering, sorting and response rendering for one request snapshot.
type CSVValue struct {
	text    string
	kind    string
	number  decimal
	instant time.Time
	null    bool
}

// CSVTextValue preserves the distinction between an empty string and SQL NULL.
func CSVTextValue(text string, present bool) CSVValue {
	if !present {
		return CSVValue{null: true}
	}
	return CSVValue{text: text}
}

func (v CSVValue) Null() bool   { return v.null }
func (v CSVValue) Text() string { return v.text }

// Time returns the parsed value of a non-null temporal cell in its source zone.
func (v CSVValue) Time() time.Time { return v.instant }

func (v CSVValue) JSON() any {
	if v.null {
		return nil
	}
	switch v.kind {
	case "JSON":
		return json.RawMessage(v.text)
	case "INTEGER", "DECIMAL":
		return json.Number(v.text)
	case "BOOLEAN":
		return v.text == "true"
	default:
		return v.text
	}
}

// CompareColumn keeps SQL NULL and incompatible column types unknown in
// predicates. Compare alone also defines a total order for sorting nulls.
func (v CSVValue) CompareColumn(other CSVValue) (int, bool) {
	if v.null || other.null {
		return 0, false
	}
	numeric := func(kind string) bool { return kind == "INTEGER" || kind == "DECIMAL" }
	if v.kind != other.kind && !(numeric(v.kind) && numeric(other.kind)) {
		return 0, false
	}
	return v.Compare(other), true
}

func (v CSVValue) Compare(other CSVValue) int {
	if v.null || other.null {
		if v.null == other.null {
			return 0
		}
		if v.null {
			return 1
		}
		return -1
	}
	switch v.kind {
	case "DECIMAL", "INTEGER":
		return compareDecimal(v.number, other.number)
	case "DATE", "TIME", "TIME_TZ", "DATETIME", "DATETIME_TZ":
		return v.instant.Compare(other.instant)
	default:
		return strings.Compare(v.text, other.text)
	}
}

func (t CSVTable) Cell(col int, raw string) CSVValue {
	if c := t.typed[col]; c != nil {
		return c.values[raw]
	}
	if t.jsonRows {
		if raw == "null" {
			return CSVValue{null: true}
		}
		if len(raw) > 0 && raw[0] == '"' {
			var value string
			_ = json.Unmarshal([]byte(raw), &value)
			return CSVValue{text: value}
		}
		return CSVValue{kind: "JSON", text: raw}
	}
	return CSVValue{text: raw}
}

// TemporalColumn describes the fields actually present in the source.
// A TIME cell's internal placeholder date is not a calendar value.
func (t CSVTable) TemporalColumn(col int) (date, clock bool) {
	if c := t.typed[col]; c != nil {
		switch c.Type {
		case "DATE":
			return true, false
		case "TIME", "TIME_TZ":
			return false, true
		case "DATETIME", "DATETIME_TZ":
			return true, true
		}
	}
	return false, false
}

// TextColumn reports whether a local filter may apply string functions
// without converting a typed number, boolean or temporal value.
func (t CSVTable) TextColumn(col int) bool {
	return col >= 0 && col < len(t.Columns) && t.typed[col] == nil
}

func (t CSVTable) Operand(col int, raw string) (CSVValue, error) {
	if c := t.typed[col]; c != nil {
		return c.parse(raw)
	}
	return CSVValue{text: raw}, nil
}

func (s CSVSourceData) Table() (CSVTable, error) {
	t, err := ParseCSVTable(s.Contents)
	if err != nil {
		return t, err
	}
	declared := make([]bool, len(t.Columns))
	for name, spec := range s.ColumnTypes {
		col := t.ColumnIndex(name, true)
		if col < 0 {
			return t, fmt.Errorf("unknown CSV column %q", name)
		}
		if declared[col] {
			return t, fmt.Errorf("duplicate type for CSV column %q", name)
		}
		declared[col] = true
		c := &csvTypedColumn{CSVColumnType: spec}
		var loc *datelocale.Locale
		if spec.Locale != "" {
			if spec.Format == "" {
				return t, fmt.Errorf("column %q: locale requires a temporal format", name)
			}
			loc, err = datelocale.Lookup(spec.Locale)
			if err != nil {
				return t, fmt.Errorf("column %q: %w", name, err)
			}
		}
		switch spec.Type {
		case "DATE", "TIME", "TIME_TZ", "DATETIME", "DATETIME_TZ":
			if spec.Format != "" {
				pattern := spec.Format
				if spec.Type == "TIME" || spec.Type == "TIME_TZ" {
					pattern = "yyyy-MM-dd " + pattern
				}
				c.pattern, err = compileCSVDatePattern(pattern, loc)
				if err != nil {
					return t, fmt.Errorf("column %q: %w", name, err)
				}
			}
		case "STRING", "BOOLEAN", "INTEGER", "DECIMAL":
			if spec.Format != "" {
				return t, fmt.Errorf("format is only supported on temporal columns: %q", name)
			}
		default:
			return t, fmt.Errorf("unknown type %q for column %q", spec.Type, name)
		}
		if spec.Type == "STRING" {
			continue
		}
		if t.typed == nil {
			t.typed = make(map[int]*csvTypedColumn)
		}
		t.typed[col] = c
		c.values = make(map[string]CSVValue)
		for i, row := range t.Rows {
			raw := row[col]
			if _, ok := c.values[raw]; ok {
				continue
			}
			v, err := c.parse(raw)
			if err != nil {
				return t, fmt.Errorf("CSV row %d, column %q: expected %s", i+2, name, spec.Type)
			}
			c.values[raw] = v
		}
	}
	return t, nil
}

var csvInteger = regexp.MustCompile(`^[+-]?[0-9]+$`)

func (c csvTypedColumn) parse(raw string) (CSVValue, error) {
	v := CSVValue{kind: c.Type, text: raw, null: raw == ""}
	if v.null {
		return v, nil
	}
	switch c.Type {
	case "BOOLEAN":
		v.text = strings.ToLower(raw)
		if v.text != "true" && v.text != "false" {
			return v, errors.New("expected boolean")
		}
	case "INTEGER", "DECIMAL":
		if c.Type == "INTEGER" && !csvInteger.MatchString(raw) {
			return v, errors.New("expected integer")
		}
		n, err := parseNumericText(raw)
		if err != nil {
			return v, err
		}
		v.number = n
		// Preserve precision and scale while converting CSV signs and leading
		// zeros to a valid JSON number.
		unsigned := strings.TrimLeft(raw, "+-")
		i := strings.IndexAny(unsigned, ".eE")
		if i < 0 {
			i = len(unsigned)
		}
		whole := strings.TrimLeft(unsigned[:i], "0")
		if whole == "" {
			whole = "0"
		}
		tail := unsigned[i:]
		if tail == "." || strings.HasPrefix(tail, ".e") || strings.HasPrefix(tail, ".E") {
			tail = ".0" + tail[1:]
		}
		v.text = whole + tail
		if raw[0] == '-' {
			v.text = "-" + v.text
		}
	default:
		var err error
		v.instant, err = c.parseTime(raw)
		if err != nil {
			return v, err
		}
	}
	return v, nil
}

// Keep previously accepted CSV formats (including uuuu years, optional
// sections and fractional seconds) on their original parser. The additional
// clock and week fields in WireMock CSV use SimpleDateFormat semantics.
func compileCSVDatePattern(pattern string, loc *datelocale.Locale) (*datePattern, error) {
	original, err := compileLocalePattern(pattern, false, loc)
	// k, K and ZZZZZ originally used only the alternate parser.
	// Keep its millisecond and clock semantics for existing CSV files.
	if strings.ContainsAny(pattern, "[]{}#") {
		return original, err
	}
	if err == nil {
		preferAlternate := false
		for _, token := range original.fields {
			if token[0] == 'k' || token[0] == 'K' || token == "ZZZZZ" {
				preferAlternate = true
				break
			}
		}
		if !preferAlternate {
			return original, nil
		}
	}
	alternate, altErr := compileLocalePattern(pattern, true, loc)
	if altErr == nil {
		for _, token := range alternate.fields {
			if dateFieldExpression(token) == "" {
				return alternate, nil
			}
		}
	}
	return original, err
}

func (c csvTypedColumn) parseTime(raw string) (time.Time, error) {
	timeOnly := c.Type == "TIME" || c.Type == "TIME_TZ"
	zoned := strings.HasSuffix(c.Type, "_TZ")
	if timeOnly {
		raw = "2000-01-01 " + raw
	}
	if c.pattern != nil {
		t, hasZone, err := c.pattern.parse(raw)
		if err == nil && hasZone != zoned {
			return time.Time{}, errors.New("time zone does not match column type")
		}
		return t, err
	}
	if c.Type == "DATE" {
		return time.Parse(time.DateOnly, raw)
	}
	layout := "2006-01-02T15:04"
	if timeOnly {
		layout = "2006-01-02 15:04"
	}
	zone := ""
	if zoned {
		zone = "Z07:00"
		if c.Type == "DATETIME_TZ" && strings.HasSuffix(raw, "]") {
			value, region, ok := strings.Cut(raw, "[")
			if !ok || region == "]" {
				return time.Time{}, errors.New("invalid time zone")
			}
			if _, err := time.LoadLocation(strings.TrimSuffix(region, "]")); err != nil {
				return time.Time{}, err
			}
			// The explicit offset identifies the instant, including on DST transitions.
			raw = value
		}
	}
	t, err := time.Parse(layout+":05"+zone, raw)
	if err != nil {
		return time.Parse(layout+zone, raw)
	}
	return t, nil
}

// AppendJSONRow retains each database cell's JSON type and exact numeric representation.
func (t *CSVTable) AppendJSONRow(data []byte) error {
	var cells map[string]json.RawMessage
	if err := json.Unmarshal(data, &cells); err != nil {
		return err
	}
	if t.Columns == nil {
		if len(cells) == 0 || len(cells) > 128 {
			return errors.New("database source requires 1 to 128 columns")
		}
		t.Columns = make([]string, 0, len(cells))
		for name := range cells {
			t.Columns = append(t.Columns, name)
		}
		slices.Sort(t.Columns)
		t.jsonRows = true
	}
	row := make([]string, len(t.Columns))
	for i, col := range t.Columns {
		value, ok := cells[col]
		if !ok || len(cells) != len(t.Columns) {
			return errors.New("database source columns changed during read")
		}
		row[i] = string(value)
	}
	t.Rows = append(t.Rows, row)
	return nil
}

// ForLocalFilter prepares a read-only database snapshot for CSV predicates.
// Keep JSON strings (including empty strings) distinct from null, and compare
// numbers as exact decimals. The original table remains usable for export.
func (t CSVTable) ForLocalFilter() (CSVTable, error) {
	if !t.jsonRows {
		return t, nil
	}
	t.typed = make(map[int]*csvTypedColumn)
	for i := range t.Columns {
		var kind string
		for _, row := range t.Rows {
			raw := row[i]
			if raw == "null" {
				continue
			}
			next := "DECIMAL"
			switch raw[0] {
			case 't', 'f':
				next = "BOOLEAN"
			case '"', '[', '{':
				next = "JSON"
			}
			if kind != "" && kind != next {
				return CSVTable{}, errors.New("inconsistent database column types")
			}
			kind = next
		}
		if kind == "" || kind == "JSON" {
			continue
		}
		c := &csvTypedColumn{CSVColumnType: CSVColumnType{Type: kind}, values: map[string]CSVValue{"null": {null: true}}}
		for _, row := range t.Rows {
			raw := row[i]
			if _, ok := c.values[raw]; ok {
				continue
			}
			v, err := c.parse(raw)
			if err != nil {
				return CSVTable{}, errors.New("unsupported database column value")
			}
			c.values[raw] = v
		}
		t.typed[i] = c
	}
	return t, nil
}
