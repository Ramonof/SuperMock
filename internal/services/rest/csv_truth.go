package rest

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

var csvBooleanColumn = regexp.MustCompile(`(?i)^(` + csvIdentifier + `)\s+`)
var csvTruthSuffix = regexp.MustCompile(`(?i)^IS\s+(NOT\s+)?(TRUE|FALSE|UNKNOWN)\b`)

// A truth test applies to one predicate, before AND and OR. A plain column
// is accepted here only with an explicit test, never as an implicit filter.
func (p *csvPredicateParser) primary(depth int) (*csvPredicate, error) {
	start := p.nodes
	node, err := p.atom(depth)
	if err != nil {
		return nil, err
	}
	m := csvTruthSuffix.FindStringSubmatch(p.rest)
	if m == nil {
		if node.op == "BOOLEAN" {
			return nil, errors.New("expected a boolean test")
		}
		return node, nil
	}
	p.advance(len(m[0]))
	op := "IS " + strings.ToUpper(m[2])
	if op == "IS UNKNOWN" && node.op != "BOOLEAN" {
		// SQL Server and Oracle need to evaluate both the predicate and its
		// negation. Count both copies to bound SQL size for nested expressions.
		p.nodes += p.nodes - start
	}
	p.nodes++
	if p.nodes > 256 {
		return nil, errors.New("CSV filter exceeds expression complexity limit")
	}
	result := &csvPredicate{op: op, left: node}
	if m[1] != "" {
		result = &csvPredicate{op: "NOT", left: result}
	}
	return result, nil
}

func (p csvPredicate) bindTruth(table models.CSVTable, meta requestMetadata) func([]string) csvTruth {
	want := csvUnknown
	switch p.op {
	case "IS TRUE":
		want = csvTrue
	case "IS FALSE":
		want = csvFalse
	}
	if p.left.op == "BOOLEAN" {
		col := slices.Index(table.Columns, p.left.column)
		if col < 0 {
			return func([]string) csvTruth { return csvUnknown }
		}
		return func(row []string) csvTruth {
			cell := table.Cell(col, row[col])
			value := csvUnknown
			if !cell.Null() {
				b, ok := cell.JSON().(bool)
				if !ok {
					return csvUnknown
				}
				value = csvFalse
				if b {
					value = csvTrue
				}
			}
			if value == want {
				return csvTrue
			}
			return csvFalse
		}
	}
	eval := p.left.bind(table, meta)
	return func(row []string) csvTruth {
		if eval(row) == want {
			return csvTrue
		}
		return csvFalse
	}
}

func writeSQLTruth(sql *strings.Builder, p *csvPredicate, driver string, write func(*csvPredicate)) {
	// BIT and numeric flags are not predicates on SQL Server and Oracle.
	native := driver == "postgresql" || driver == "mysql"
	if p.left.op == "BOOLEAN" {
		column := "t." + dbsource.QuoteIdentifier(driver, p.left.column)
		if native {
			sql.WriteString("(" + column + " " + p.op + ")")
			return
		}
		switch p.op {
		case "IS TRUE":
			sql.WriteString("(CASE WHEN " + column + " = 1 THEN 1 ELSE 0 END = 1)")
		case "IS FALSE":
			sql.WriteString("(CASE WHEN " + column + " = 0 THEN 1 ELSE 0 END = 1)")
		case "IS UNKNOWN":
			sql.WriteString("(" + column + " IS NULL)")
		}
		return
	}
	if native {
		sql.WriteString("((")
		write(p.left)
		sql.WriteString(") " + p.op + ")")
		return
	}
	sql.WriteString("(CASE WHEN ")
	if p.op == "IS FALSE" {
		sql.WriteString("NOT ")
	}
	sql.WriteByte('(')
	write(p.left)
	if p.op == "IS UNKNOWN" {
		sql.WriteString(") THEN 0 WHEN NOT (")
		write(p.left)
		sql.WriteString(") THEN 0 ELSE 1 END = 1)")
	} else {
		sql.WriteString(") THEN 1 ELSE 0 END = 1)")
	}
}
