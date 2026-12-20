package rest

import (
	"strings"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

// A text expression is a single column, a bound value, or an ordered list of
// operands joined by ||. Wrapping functions apply after the children. For a
// compound expression column identifies its first referenced source column.
type csvString struct {
	column csvColumn
	value  *csvPredicate
	terms  []*csvString
	ops    csvTextOps
}

// Probe without consuming arithmetic or the opening of a predicate group.
func (p *csvPredicateParser) textExpression(depth int) *csvString {
	if !csvTextCall.MatchString(p.rest) && !strings.Contains(p.rest, "||") {
		return nil
	}
	probe := *p
	arg := probe.stringArgument(depth)
	if arg == nil || len(arg.ops) == 0 && len(arg.terms) == 0 {
		return nil
	}
	*p = probe
	return arg
}

func (p *csvPredicateParser) stringArgument(depth int) *csvString {
	left := p.textAtom(depth)
	if left == nil || !strings.HasPrefix(p.rest, "||") {
		return left
	}
	result := &csvString{column: left.column, terms: []*csvString{left}}
	for strings.HasPrefix(p.rest, "||") {
		p.advance(2)
		part := p.textAtom(depth)
		if part == nil {
			return nil
		}
		result.terms = append(result.terms, part)
		if result.column == "" {
			result.column = part.column
		}
	}
	return result
}

func (p *csvPredicateParser) textAtom(depth int) *csvString {
	p.nodes++
	if depth > 64 || p.nodes > 256 {
		return nil
	}
	if m := csvTextCall.FindStringSubmatch(p.rest); m != nil {
		op := csvTextOp{name: strings.ToUpper(m[1])}
		p.advance(len(m[0]))
		if op.name == "TRIM" && p.trimPrefix(&op) != nil {
			return nil
		}
		child := p.stringArgument(depth + 1)
		if child == nil {
			return nil
		}
		if op.name == "SUBSTRING" {
			bounds, err := p.substringBounds()
			if err != nil {
				return nil
			}
			op.substring = bounds
		} else if strings.HasPrefix(p.rest, ")") {
			p.advance(1)
		} else {
			return nil
		}
		child.ops = append(csvTextOps{op}, child.ops...)
		return child
	}
	if strings.HasPrefix(p.rest, "(") {
		p.advance(1)
		arg := p.stringArgument(depth + 1)
		if arg == nil || !strings.HasPrefix(p.rest, ")") {
			return nil
		}
		p.advance(1)
		return arg
	}
	if strings.HasPrefix(p.rest, "'") || strings.HasPrefix(p.rest, "{{") {
		v, err := p.simpleOperand("", "")
		if err != nil || v == nil {
			return nil
		}
		return &csvString{value: v}
	}
	col := csvTextColumn.FindString(p.rest)
	switch strings.ToUpper(col) {
	case "NULL":
		p.advance(4)
		return &csvString{value: &csvPredicate{op: "NULL"}}
	case "", "TRUE", "FALSE", "AND", "OR", "NOT", "SELECT", "FROM", "WHERE", "UNION":
		return nil
	}
	p.advance(len(col))
	return &csvString{column: csvColumn(col)}
}

func (s *csvString) valid(t models.CSVTable) bool {
	if s == nil || s.value != nil {
		return true
	}
	if len(s.terms) == 0 {
		return t.TextColumn(s.column.index(t))
	}
	for _, child := range s.terms {
		if !child.valid(t) {
			return false
		}
	}
	return true
}

func (s *csvString) bodyFields() csvBodyFields {
	if s == nil {
		return 0
	}
	fields := s.value.bodyFields()
	for _, child := range s.terms {
		fields |= child.bodyFields()
	}
	return fields
}

type csvCellReader func([]string) models.CSVValue

func (s *csvString) bind(t models.CSVTable, meta requestMetadata) csvCellReader {
	if s.value != nil {
		raw, ok := s.value.operandValue(meta)
		v := models.CSVTextValue(s.ops.apply(raw), ok && s.value.op != "NULL")
		return func([]string) models.CSVValue { return v }
	}
	if len(s.terms) == 0 {
		col := s.column.index(t)
		return func(row []string) models.CSVValue { return s.ops.cell(t, col, row) }
	}
	parts := make([]csvCellReader, len(s.terms))
	for i, child := range s.terms {
		parts[i] = child.bind(t, meta)
	}
	join := func(row []string) models.CSVValue {
		var out strings.Builder
		for _, read := range parts {
			v := read(row)
			// Bound repeated substitutions just as for a templated literal.
			if v.Null() || out.Len()+len(v.Text()) > 64<<10 {
				return models.CSVTextValue("", false)
			}
			out.WriteString(v.Text())
		}
		return models.CSVTextValue(s.ops.apply(out.String()), true)
	}
	if s.column == "" {
		value := join(nil)
		return func([]string) models.CSVValue { return value }
	}
	return join
}

func (s *csvString) write(sql *strings.Builder, driver string, operand func(csvPredicate)) {
	// Oracle treats NULL as an empty string in a concatenation. Check
	// leaves once, avoiding exponential SQL expansion for nested joins.
	if driver == "oracle" && len(s.terms) > 0 {
		sql.WriteString("(CASE WHEN ")
		s.writeNullChecks(sql, operand)
		sql.WriteString(" THEN NULL ELSE ")
		s.writeValue(sql, driver, operand)
		sql.WriteString(" END)")
		return
	}
	s.writeValue(sql, driver, operand)
}

func (s *csvString) writeNullChecks(sql *strings.Builder, operand func(csvPredicate)) {
	if len(s.terms) == 0 {
		s.writeValue(sql, "oracle", operand)
		sql.WriteString(" IS NULL")
		return
	}
	for i, term := range s.terms {
		if i > 0 {
			sql.WriteString(" OR ")
		}
		term.writeNullChecks(sql, operand)
	}
}

func (s *csvString) writeValue(sql *strings.Builder, driver string, operand func(csvPredicate)) {
	s.ops.write(sql, driver, operand, func() {
		if s.value != nil {
			operand(*s.value)
			return
		}
		if len(s.terms) == 0 {
			sql.WriteString("t." + dbsource.QuoteIdentifier(driver, s.column.name()))
			return
		}
		sep := " || "
		switch driver {
		case "mysql":
			sql.WriteString("CONCAT")
			sep = ", "
		case "sqlserver":
			sep = " + "
		}
		sql.WriteByte('(')
		for i, term := range s.terms {
			if i != 0 {
				sql.WriteString(sep)
			}
			if driver == "sqlserver" {
				sql.WriteString("CAST(")
			}
			term.writeValue(sql, driver, operand)
			if driver == "sqlserver" {
				sql.WriteString(" AS nvarchar(max))")
			}
		}
		sql.WriteByte(')')
	})
}
