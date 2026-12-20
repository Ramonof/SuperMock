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
var csvInStart = regexp.MustCompile(`(?i)^(NOT\s+)?IN\s*\(`)
var csvNullCheck = regexp.MustCompile(`(?i)^IS\s+(NOT\s+)?NULL\b`)
var csvDistinct = regexp.MustCompile(`(?i)^IS\s+(NOT\s+)?DISTINCT\s+FROM\b\s*`)
var csvNullLiteral = regexp.MustCompile(`(?i)^NULL\b`)

const csvSame = "IS NOT DISTINCT FROM"

type csvPredicate struct {
	op, operand           string
	column                csvColumn
	columnText, valueText *csvString
	patternText           *csvString
	source                bool // EXISTS scans the bound source instead of testing just the current row
	arithmetic, rhs       *csvArithmetic
	escape                rune
	ref                   *templatePart
	list                  []csvPredicate
	parts                 []csvValuePart
	left, right           *csvPredicate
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
	text := probe.textExpression(depth)
	var lhs *csvArithmetic
	if text != nil {
		if text.column == "" {
			return nil, errors.New("expected a source column in text expression")
		}
		lhs = &csvArithmetic{column: text.column}
	} else {
		lhs = probe.numberExpression(1, depth, false)
	}
	if lhs != nil && lhs.hasColumn() {
		node, err := probe.afterColumn(lhs, depth, probe.nodes-p.nodes)
		if err != nil {
			return nil, err
		}
		if node != nil {
			*p = probe
			if text != nil {
				if err := node.setColumnText(text); err != nil {
					return nil, err
				}
			}
			return node, nil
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

// A leading NULL followed by || belongs to the full text expression.
func (p *csvPredicateParser) takeNull() bool {
	lit := csvNullLiteral.FindString(p.rest)
	if lit == "" || strings.HasPrefix(strings.TrimSpace(p.rest[len(lit):]), "||") {
		return false
	}
	p.advance(len(lit))
	return true
}

func (p *csvPredicateParser) afterColumn(lhs *csvArithmetic, depth, lhsCost int) (*csvPredicate, error) {
	if m := csvNullCheck.FindStringSubmatch(p.rest); m != nil {
		p.advance(len(m[0]))
		return csvNullPredicate(lhs, m[1] != ""), nil
	}
	if m := csvDistinct.FindStringSubmatch(p.rest); m != nil {
		p.advance(len(m[0]))
		if p.takeNull() {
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
	if m := csvComparison.FindStringSubmatch(p.rest); m != nil {
		p.advance(len(m[0]))
		return p.comparison(lhs, strings.ToUpper(m[1]), depth, lhsCost)
	}
	if lhs.column != "" {
		if m := csvLikeStart.FindStringSubmatch(p.rest); m != nil {
			return p.like(lhs.column, m)
		}
	}
	if m := csvInStart.FindStringSubmatch(p.rest); m != nil {
		p.advance(len(m[0]))
		return p.inList(lhs, m[1] != "", depth)
	}
	return nil, nil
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

func (p *csvPredicateParser) comparison(term *csvArithmetic, op string, depth, lhsCost int) (*csvPredicate, error) {
	if !strings.HasSuffix(op, "BETWEEN") {
		return p.compareTo(term, op, depth)
	}
	symmetric := false
	for _, modifier := range []string{"SYMMETRIC", "ASYMMETRIC"} {
		if p.keyword(modifier) {
			probe := *p
			probe.advance(len(modifier))
			// Preserve a column named symmetric or asymmetric as the lower bound.
			if !probe.keyword("AND") {
				*p = probe
				symmetric = modifier == "SYMMETRIC"
			}
			break
		}
	}
	start := p.nodes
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
	if symmetric {
		// Expand both inclusive orderings before applying NOT. Unlike sorting
		// bounds in Go, this also preserves SQL UNKNOWN and column coercions.
		// Charge the additional pair of comparisons and both operand trees.
		p.nodes += 2*lhsCost + (p.nodes - start) + 3
		if p.nodes > 256 {
			return nil, errors.New("CSV filter exceeds expression complexity limit")
		}
		reverseLo, reverseHi := *hi, *lo
		reverseLo.op, reverseHi.op = ">=", "<="
		reverse := &csvPredicate{op: "AND", left: &reverseLo, right: &reverseHi}
		node = &csvPredicate{op: "OR", left: node, right: reverse}
	}
	if strings.HasPrefix(op, "NOT") {
		return &csvPredicate{op: "NOT", left: node}, nil
	}
	return node, nil
}

func (p *csvPredicateParser) compareTo(lhs *csvArithmetic, op string, depth int) (*csvPredicate, error) {
	if text := p.textExpression(depth); text != nil {
		if lhs.column == "" {
			return nil, errors.New("cannot compare arithmetic with text")
		}
		return &csvPredicate{op: op, column: lhs.column, valueText: text}, nil
	}
	// A standalone value uses the column type. An arithmetic operator
	// following it requires the complete numeric expression instead.
	probe := *p
	value, err := probe.simpleOperand(lhs.column, op)
	if err != nil {
		return nil, err
	}
	if value != nil && (probe.rest == "" || !strings.ContainsAny(probe.rest[:1], "+-*/%")) {
		*p = probe
		if lhs.op != "" {
			value.arithmetic = lhs
		}
		return value, nil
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

func (p *csvPredicateParser) inList(lhs *csvArithmetic, negate bool, depth int) (*csvPredicate, error) {
	node := &csvPredicate{op: "IN", column: lhs.column}
	if lhs.op != "" {
		node.arithmetic = lhs
	}
	for {
		p.nodes++
		if p.nodes > 256 {
			return nil, errors.New("CSV filter exceeds expression complexity limit")
		}
		var value csvPredicate
		if p.takeNull() {
			value.op = "NULL"
		} else {
			operand, err := p.compareTo(lhs, "=", depth)
			if err != nil {
				return nil, err
			}
			value = *operand
			if value.arithmetic != nil {
				// Bind the common left side once, even for long lists.
				node.arithmetic = lhs
				value.arithmetic = nil
			}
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
	if node.arithmetic != nil && node.usesText() {
		return nil, errors.New("cannot mix arithmetic and text functions in IN")
	}
	if negate {
		return &csvPredicate{op: "NOT", left: node}, nil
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
		if p.op == "IN" {
			return p.bindNumericList(table, meta)
		}
		return p.bindArithmetic(table, meta)
	}
	column := p.column.index(table)
	if column < 0 || p.usesText() && !table.TextColumn(column) || !p.columnText.valid(table) || !p.valueText.valid(table) {
		return func([]string) csvTruth { return csvUnknown }
	}
	readLeft := func(row []string) models.CSVValue { return table.Cell(column, row[column]) }
	if p.columnText != nil {
		readLeft = p.columnText.bind(table, meta)
	}
	if p.op == "IS NULL" || p.op == "IS NOT NULL" {
		wantNull := p.op == "IS NULL"
		return func(row []string) csvTruth {
			if readLeft(row).Null() == wantNull {
				return csvTrue
			}
			return csvFalse
		}
	}
	if p.op == "LIKE" {
		return p.bindLike(readLeft, meta)
	}
	if p.op == "IN" {
		return p.bindList(table, column, meta, readLeft)
	}
	if p.rhs != nil || p.valueText != nil {
		var readRight csvCellReader
		if p.valueText != nil {
			readRight = p.valueText.bind(table, meta)
		} else {
			other := p.rhs.column.index(table)
			if other < 0 || p.usesText() && !table.TextColumn(other) {
				return func([]string) csvTruth { return csvUnknown }
			}
			readRight = func(row []string) models.CSVValue { return table.Cell(other, row[other]) }
		}
		return func(row []string) csvTruth {
			a, b := readLeft(row), readRight(row)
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
		if p.op == csvSame && p.dynamicOperand() {
			if _, ok := p.operandValue(meta); !ok {
				return func(row []string) csvTruth { return p.compareNulls(readLeft(row).Null(), true) }
			}
		}
		return func([]string) csvTruth { return csvUnknown }
	}
	return func(row []string) csvTruth {
		cell := readLeft(row)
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
	operand, present := p.operandValue(meta)
	if !present || p.op == "NULL" {
		return models.CSVValue{}, false
	}
	v, err := table.Operand(column, operand)
	return v, err == nil && !v.Null()
}

func (p csvPredicate) bindList(table models.CSVTable, column int, meta requestMetadata, readLeft csvCellReader) func([]string) csvTruth {
	values := make([]models.CSVValue, 0, len(p.list))
	var columns []csvCellReader
	miss := csvFalse
	for _, item := range p.list {
		if item.valueText != nil {
			if !item.valueText.valid(table) {
				miss = csvUnknown
				continue
			}
			columns = append(columns, item.valueText.bind(table, meta))
			continue
		}
		if item.rhs != nil {
			idx := item.rhs.column.index(table)
			if idx < 0 {
				miss = csvUnknown
			} else {
				columns = append(columns, func(row []string) models.CSVValue { return table.Cell(idx, row[idx]) })
			}
			continue
		}
		v, ok := item.boundValue(table, column, meta)
		if ok {
			values = append(values, v)
		} else {
			miss = csvUnknown
		}
	}
	slices.SortFunc(values, models.CSVValue.Compare)
	return func(row []string) csvTruth {
		cell := readLeft(row)
		if cell.Null() {
			return csvUnknown
		}
		if _, ok := slices.BinarySearchFunc(values, cell, models.CSVValue.Compare); ok {
			return csvTrue
		}
		result := miss
		for _, other := range columns {
			v := other(row)
			if cmp, ok := cell.CompareColumn(v); !ok {
				result = csvUnknown
			} else if cmp == 0 {
				return csvTrue
			}
		}
		return result
	}
}
