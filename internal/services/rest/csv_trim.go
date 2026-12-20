package rest

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Consume a complete prefix only. LEADING and BOTH can still be column
// names in single-argument TRIM, and a quoted operand may be a literal.
var csvTrimPrefix = regexp.MustCompile(`(?i)^(?:(LEADING|TRAILING|BOTH)\b\s*)?(?:('(?:''|[^'])*')\s*)?FROM\b`)

func (p *csvPredicateParser) trimPrefix(op *csvTextOp) error {
	m := csvTrimPrefix.FindStringSubmatch(p.rest)
	if m == nil {
		return nil
	}
	p.advance(len(m[0]))
	switch strings.ToUpper(m[1]) {
	case "LEADING":
		op.name = "LTRIM"
	case "TRAILING":
		op.name = "RTRIM"
	}
	if m[2] != "" {
		char := strings.ReplaceAll(m[2][1:len(m[2])-1], "''", "'")
		if char == "\x00" || !utf8.ValidString(char) || utf8.RuneCountInString(char) != 1 {
			return errors.New("TRIM expects a single character")
		}
		if char != " " {
			op.trimChar = char
		}
	}
	return nil
}

func (op csvTextOp) openTrim(sql *strings.Builder, driver string, operand func(csvPredicate)) {
	sql.WriteString("TRIM(")
	switch op.name {
	case "LTRIM":
		sql.WriteString("LEADING ")
	case "RTRIM":
		sql.WriteString("TRAILING ")
	}
	if driver == "sqlserver" {
		// The character argument cannot be a LOB, even if the driver
		// binds strings as nvarchar(max). A UTF-16 pair needs two units.
		sql.WriteString("CAST(")
	}
	operand(csvPredicate{operand: op.trimChar})
	if driver == "sqlserver" {
		sql.WriteString(" AS nvarchar(2))")
	}
	sql.WriteString(" FROM ")
}
