package rest

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"SuperStub/internal/domain/models"
)

const csvOperand = `(?:'((?:''|[^'])*)'|(true\b|false\b|[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:e[+-]?[0-9]+)?))`

var csvComparison = regexp.MustCompile(`(?i)^(==|=|<>|!=|<=|>=|<|>|(?:NOT\s+)?BETWEEN\b)\s*`)
var csvUpperBound = regexp.MustCompile(`(?i)^AND\b\s*`)
var csvScalar = regexp.MustCompile(`(?i)^` + csvOperand)
var csvInStart = regexp.MustCompile(`(?i)^(` + csvIdentifier + `)\s+(NOT\s+)?IN\s*\(`)
var csvInItem = regexp.MustCompile(`(?i)^(?:` + csvOperand + `|(NULL\b))`)
var csvNullCheck = regexp.MustCompile(`(?i)^IS\s+(NOT\s+)?NULL\b`)
var csvDistinct = regexp.MustCompile(`(?i)^IS\s+(NOT\s+)?DISTINCT\s+FROM\b\s*`)
var csvNullLiteral = regexp.MustCompile(`(?i)^NULL\b`)

const csvSame = "IS NOT DISTINCT FROM"

type csvPredicate struct {
	op, column, operand string
	source              bool // EXISTS scans the bound source instead of testing just the current row
	arithmetic, rhs     *csvArithmetic
	escape              rune
	ref                 *templatePart
	list                []csvPredicate
	left, right         *csvPredicate
}

type csvPredicateParser struct {
	rest  string
	nodes int
}

func (p *csvPredicateParser) advance(n int) {
	p.rest = strings.TrimLeft(p.rest[n:], " \t\r\n")
}

func (p *csvPredicateParser) keyword(word string) bool {
	if len(p.rest) < len(word) || !strings.EqualFold(p.rest[:len(word)], word) {
		return false
	}
	if len(p.rest) == len(word) {
		return true
	}
	next := p.rest[len(word)]
	return strings.ContainsRune(" \t\r\n(\"", rune(next))
}

func (p *csvPredicateParser) expression(minPrecedence, depth int) (*csvPredicate, error) {
	left, err := p.primary(depth)
	if err != nil {
		return nil, err
	}
	for {
		op, precedence := "", 0
		switch {
		case p.keyword("AND"):
			op, precedence = "AND", 2
		case p.keyword("OR"):
			op, precedence = "OR", 1
		}
		if precedence < minPrecedence {
			return left, nil
		}
		p.advance(len(op))
		right, err := p.expression(precedence+1, depth)
		if err != nil {
			return nil, err
		}
		left = &csvPredicate{op: op, left: left, right: right}
	}
}

func (p *csvPredicateParser) atom(depth int) (*csvPredicate, error) {
	p.nodes++
	if depth > 64 || p.nodes > 256 {
		return nil, errors.New("CSV filter exceeds expression complexity limit")
	}
	// A parenthesis can open a numeric expression or a boolean group.
	// Commit the numeric parse only if a comparison follows it.
	probe := *p
	if lhs := probe.numberExpression(1, depth, false); lhs != nil && lhs.hasColumn() {
		if m := csvNullCheck.FindStringSubmatch(probe.rest); m != nil {
			*p = probe
			p.advance(len(m[0]))
			return csvNullPredicate(lhs, m[1] != ""), nil
		}
		if m := csvDistinct.FindStringSubmatch(probe.rest); m != nil {
			*p = probe
			p.advance(len(m[0]))
			if lit := csvNullLiteral.FindString(p.rest); lit != "" {
				p.advance(len(lit))
				return csvNullPredicate(lhs, m[1] == ""), nil
			}
			node, err := p.compareTo(lhs, csvSame, depth)
			if err != nil {
				return nil, err
			}
			if m[1] == "" {
				node = &csvPredicate{op: "NOT", left: node}
			}
			return node, nil
		}
		if m := csvComparison.FindStringSubmatch(probe.rest); m != nil {
			*p = probe
			p.advance(len(m[0]))
			return p.comparison(lhs, strings.ToUpper(m[1]), depth)
		}
	}
	if prefix := csvExistsStart.FindString(p.rest); prefix != "" {
		p.advance(len(prefix))
		return p.exists(depth)
	}
	if strings.HasPrefix(p.rest, "(") {
		p.advance(1)
		node, err := p.expression(1, depth+1)
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(p.rest, ")") {
			return nil, errors.New("unclosed group in CSV filter")
		}
		p.advance(1)
		return node, nil
	}
	if like := csvLikeStart.FindStringSubmatch(p.rest); like != nil {
		return p.like(like)
	}
	if start := csvInStart.FindStringSubmatch(p.rest); start != nil {
		p.advance(len(start[0]))
		return p.inList(csvColumn(start[1]), start[2] != "")
	}
	if col := csvBooleanColumn.FindStringSubmatch(p.rest); col != nil && csvTruthSuffix.MatchString(p.rest[len(col[0]):]) {
		p.advance(len(col[0]))
		return &csvPredicate{op: "BOOLEAN", column: csvColumn(col[1])}, nil
	}
	if !p.keyword("NOT") {
		return nil, errors.New("expected a CSV column comparison")
	}
	p.advance(3)
	child, err := p.primary(depth + 1)
	if err != nil {
		return nil, err
	}
	return &csvPredicate{op: "NOT", left: child}, nil
}

func csvNullPredicate(lhs *csvArithmetic, negate bool) *csvPredicate {
	node := &csvPredicate{op: "IS NULL", column: lhs.column}
	if negate {
		node.op = "IS NOT NULL"
	}
	if lhs.op != "" {
		node.arithmetic = lhs
	}
	return node
}

// A missing request operand is bound as NULL, just as it is for external SQL.
// An invalid literal or incompatible type must not satisfy a negated filter.
func (p csvPredicate) compareNulls(a, b bool) csvTruth {
	if p.op != csvSame {
		return csvUnknown
	}
	if a == b {
		return csvTrue
	}
	return csvFalse
}

func (p *csvPredicateParser) comparison(term *csvArithmetic, op string, depth int) (*csvPredicate, error) {
	if !strings.HasSuffix(op, "BETWEEN") {
		return p.compareTo(term, op, depth)
	}
	lo, err := p.compareTo(term, ">=", depth)
	if err != nil {
		return nil, err
	}
	upper := csvUpperBound.FindString(p.rest)
	if upper == "" {
		return nil, errors.New("BETWEEN requires an upper bound after AND")
	}
	p.advance(len(upper))
	hi, err := p.compareTo(term, "<=", depth)
	if err != nil {
		return nil, err
	}
	node := &csvPredicate{op: "AND", left: lo, right: hi}
	if strings.HasPrefix(op, "NOT") {
		return &csvPredicate{op: "NOT", left: node}, nil
	}
	return node, nil
}

func (p *csvPredicateParser) compareTo(lhs *csvArithmetic, op string, depth int) (*csvPredicate, error) {
	// Keep a single literal on the existing typed path, including signed
	// numbers, exponents, booleans and quoted request substitutions.
	if m := csvScalar.FindStringSubmatch(p.rest); m != nil {
		tail := strings.TrimLeft(p.rest[len(m[0]):], " \t\r\n")
		if tail == "" || !strings.ContainsAny(tail[:1], "+-*/%") {
			p.advance(len(m[0]))
			node, err := csvOperandPredicate(lhs.column, op, m[1], m[2])
			if err != nil {
				return nil, err
			}
			if lhs.op != "" {
				node.arithmetic = lhs
			}
			return node, nil
		}
	}
	rhs := p.numberExpression(1, depth, true)
	if rhs == nil {
		return nil, errors.New("expected a comparison value or column expression")
	}
	node := &csvPredicate{op: op, column: lhs.column, rhs: rhs}
	if lhs.op != "" || rhs.op != "" || rhs.literal != "" || rhs.ref != nil {
		node.arithmetic = lhs
	}
	return node, nil
}

func (p *csvPredicateParser) inList(column string, negate bool) (*csvPredicate, error) {
	node := &csvPredicate{op: "IN", column: column}
	for {
		p.nodes++
		if p.nodes > 256 {
			return nil, errors.New("CSV filter exceeds expression complexity limit")
		}
		m := csvInItem.FindStringSubmatch(p.rest)
		if m == nil {
			return nil, errors.New("IN requires a comma-separated list of CSV operands")
		}
		p.advance(len(m[0]))
		var value csvPredicate
		if m[3] != "" {
			value.op = "NULL"
		} else {
			operand, err := csvOperandPredicate(column, "=", m[1], m[2])
			if err != nil {
				return nil, err
			}
			value = *operand
		}
		node.list = append(node.list, value)
		if strings.HasPrefix(p.rest, ")") {
			p.advance(1)
			break
		}
		if !strings.HasPrefix(p.rest, ",") {
			return nil, errors.New("expected comma or closing parenthesis after IN operand")
		}
		p.advance(1)
	}
	if negate {
		return &csvPredicate{op: "NOT", left: node}, nil
	}
	return node, nil
}

func csvOperandPredicate(column, op, quoted, literal string) (*csvPredicate, error) {
	node := &csvPredicate{column: column, op: op, operand: literal}
	if literal == "" {
		node.operand = strings.ReplaceAll(quoted, "''", "'")
	}
	if strings.Contains(node.operand, "{{") {
		raw, ok := strings.CutPrefix(node.operand, "{{")
		raw, closed := strings.CutSuffix(raw, "}}")
		if args, found := cutTemplateWord(raw, "jsonPath"); ok && closed && found {
			field, err := csvJSONPath(args)
			if err != nil {
				return nil, err
			}
			node.ref = field
			return node, nil
		}
		var field templatePart
		if !ok || !closed || field.parseRequestField(raw) != nil || field.field == "body" || field.field == "bodyAsBase64" {
			return nil, errors.New("data lookup expects a request field, a scalar JSONPath or a literal")
		}
		node.ref = &field
	}
	return node, nil
}

// Unknown represents a missing input. It remains unknown under NOT, so an
// absent query parameter cannot accidentally satisfy a negated comparison.
type csvTruth int8

const (
	csvFalse   csvTruth = -1
	csvUnknown csvTruth = 0
	csvTrue    csvTruth = 1
)

func (p csvPredicate) bind(table models.CSVTable, meta requestMetadata) func([]string) csvTruth {
	if p.op == "IS TRUE" || p.op == "IS FALSE" || p.op == "IS UNKNOWN" {
		return p.bindTruth(table, meta)
	}
	if p.op == "EXISTS" {
		return p.bindExists(table, meta)
	}
	if p.left != nil {
		left := p.left.bind(table, meta)
		if p.op == "NOT" {
			return func(row []string) csvTruth { return -left(row) }
		}
		right := p.right.bind(table, meta)
		if p.op == "AND" {
			return func(row []string) csvTruth {
				l := left(row)
				if l == csvFalse {
					return csvFalse
				}
				return min(l, right(row))
			}
		}
		return func(row []string) csvTruth {
			l := left(row)
			if l == csvTrue {
				return csvTrue
			}
			return max(l, right(row))
		}
	}
	if p.arithmetic != nil {
		return p.bindArithmetic(table, meta)
	}
	column := slices.Index(table.Columns, p.column)
	if column < 0 {
		return func([]string) csvTruth { return csvUnknown }
	}
	if p.op == "IS NULL" || p.op == "IS NOT NULL" {
		wantNull := p.op == "IS NULL"
		return func(row []string) csvTruth {
			if table.Cell(column, row[column]).Null() == wantNull {
				return csvTrue
			}
			return csvFalse
		}
	}
	if p.op == "LIKE" {
		return p.bindLike(table, column, meta)
	}
	if p.op == "IN" {
		return p.bindList(table, column, meta)
	}
	if p.rhs != nil {
		other := slices.Index(table.Columns, p.rhs.column)
		if other < 0 {
			return func([]string) csvTruth { return csvUnknown }
		}
		return func(row []string) csvTruth {
			a, b := table.Cell(column, row[column]), table.Cell(other, row[other])
			if a.Null() || b.Null() {
				return p.compareNulls(a.Null(), b.Null())
			}
			cmp, ok := a.CompareColumn(b)
			if !ok {
				return csvUnknown
			}
			if csvCompare(cmp, p.op) {
				return csvTrue
			}
			return csvFalse
		}
	}
	value, valid := p.boundValue(table, column, meta)
	if !valid {
		if p.op == csvSame && p.ref != nil {
			if _, ok := meta.lookup(*p.ref); !ok {
				return func(row []string) csvTruth { return p.compareNulls(table.Cell(column, row[column]).Null(), true) }
			}
		}
		return func([]string) csvTruth { return csvUnknown }
	}
	return func(row []string) csvTruth {
		cell := table.Cell(column, row[column])
		if cell.Null() {
			return p.compareNulls(true, false)
		}
		if csvCompare(cell.Compare(value), p.op) {
			return csvTrue
		}
		return csvFalse
	}
}

func (p csvPredicate) boundValue(table models.CSVTable, column int, meta requestMetadata) (models.CSVValue, bool) {
	operand, present := p.operand, true
	if p.ref != nil {
		operand, present = meta.lookup(*p.ref)
	}
	if !present || p.op == "NULL" {
		return models.CSVValue{}, false
	}
	v, err := table.Operand(column, operand)
	return v, err == nil && !v.Null()
}

func (p csvPredicate) bindList(table models.CSVTable, column int, meta requestMetadata) func([]string) csvTruth {
	values := make([]models.CSVValue, 0, len(p.list))
	miss := csvFalse
	for _, item := range p.list {
		v, ok := item.boundValue(table, column, meta)
		if ok {
			values = append(values, v)
		} else {
			miss = csvUnknown
		}
	}
	slices.SortFunc(values, models.CSVValue.Compare)
	return func(row []string) csvTruth {
		cell := table.Cell(column, row[column])
		if cell.Null() {
			return csvUnknown
		}
		if _, ok := slices.BinarySearchFunc(values, cell, models.CSVValue.Compare); ok {
			return csvTrue
		}
		return miss
	}
}
