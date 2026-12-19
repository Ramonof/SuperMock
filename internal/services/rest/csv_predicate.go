package rest

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"SuperStub/internal/domain/models"
)

const csvOperand = `(?:'((?:''|[^'])*)'|(true\b|false\b|[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:e[+-]?[0-9]+)?))`

var csvComparison = regexp.MustCompile(`(?i)^(==|=|<>|!=|<=|>=|<|>|(?:NOT\s+)?BETWEEN\b)\s*` + csvOperand)
var csvUpperBound = regexp.MustCompile(`(?i)^AND\b\s*` + csvOperand)
var csvInStart = regexp.MustCompile(`(?i)^(` + csvIdentifier + `)\s+(NOT\s+)?IN\s*\(`)
var csvInItem = regexp.MustCompile(`(?i)^(?:` + csvOperand + `|(NULL\b))`)
var csvNullCheck = regexp.MustCompile(`(?i)^(` + csvIdentifier + `)\s+IS\s+(NOT\s+)?NULL\b`)

type csvPredicate struct {
	op, column, operand string
	arithmetic          *csvArithmetic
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

func (p *csvPredicateParser) primary(depth int) (*csvPredicate, error) {
	p.nodes++
	if depth > 64 || p.nodes > 256 {
		return nil, errors.New("CSV filter exceeds expression complexity limit")
	}
	// A parenthesis can open a numeric expression or a boolean group.
	// Commit the numeric parse only if a comparison follows it.
	probe := *p
	if lhs := probe.numberExpression(1, depth); lhs != nil && lhs.hasColumn() {
		if m := csvComparison.FindStringSubmatch(probe.rest); m != nil {
			*p = probe
			p.advance(len(m[0]))
			return p.comparison(lhs, strings.ToUpper(m[1]), m[2], m[3])
		}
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
	if check := csvNullCheck.FindStringSubmatch(p.rest); check != nil {
		p.advance(len(check[0]))
		op := "IS NULL"
		if check[2] != "" {
			op = "IS NOT NULL"
		}
		return &csvPredicate{op: op, column: csvColumn(check[1])}, nil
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

func (p *csvPredicateParser) comparison(term *csvArithmetic, op, quoted, literal string) (*csvPredicate, error) {
	column := term.column
	if term.op == "" {
		term = nil // Simple comparisons retain the column's declared type.
	}
	if !strings.HasSuffix(op, "BETWEEN") {
		node, err := csvOperandPredicate(column, op, quoted, literal)
		if err != nil {
			return nil, err
		}
		node.arithmetic = term
		return node, nil
	}
	upper := csvUpperBound.FindStringSubmatch(p.rest)
	if upper == nil {
		return nil, errors.New("BETWEEN requires an upper bound after AND")
	}
	p.advance(len(upper[0]))
	lo, err := csvOperandPredicate(column, ">=", quoted, literal)
	if err != nil {
		return nil, err
	}
	hi, err := csvOperandPredicate(column, "<=", upper[1], upper[2])
	if err != nil {
		return nil, err
	}
	lo.arithmetic, hi.arithmetic = term, term
	node := &csvPredicate{op: "AND", left: lo, right: hi}
	if strings.HasPrefix(op, "NOT") {
		return &csvPredicate{op: "NOT", left: node}, nil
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
	value, valid := p.boundValue(table, column, meta)
	if !valid {
		return func([]string) csvTruth { return csvUnknown }
	}
	return func(row []string) csvTruth {
		cell := table.Cell(column, row[column])
		if cell.Null() {
			return csvUnknown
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
