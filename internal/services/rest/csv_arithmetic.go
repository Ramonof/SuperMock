package rest

import (
	"encoding/json"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
)

type csvArithmetic struct {
	op, column, literal string
	ref                 *templatePart
	left, right         *csvArithmetic
	args                []*csvArithmetic
	textArgs            []*csvPredicate
	extract             *csvExtract
	scale               int // ROUND decimal places
}

var csvNumberCall = regexp.MustCompile(`(?i)^(ABS|CEILING|CEIL|FLOOR|ROUND|MOD|COALESCE|NULLIF|CHAR_LENGTH|CHARACTER_LENGTH|OCTET_LENGTH|POSITION|EXTRACT)\s*\(`)
var csvNumericAtom = regexp.MustCompile(`(?i)^(?:` + csvIdentifier + `|[0-9]{1,18}(?:\.[0-9]{1,18})?)`)

func (expr *csvArithmetic) hasColumn() bool {
	if expr == nil {
		return false
	}
	for _, arg := range expr.textArgs {
		if arg.column != "" {
			return true
		}
	}
	for _, arg := range expr.args {
		if arg.hasColumn() {
			return true
		}
	}
	return expr.extract != nil || expr.column != "" || expr.left.hasColumn() || expr.right.hasColumn()
}

// Parse only known numeric functions, identifiers, decimal constants,
// quoted request fields and arithmetic. Request values never enter the grammar.
func (p *csvPredicateParser) numberExpression(minPrecedence, depth int, rhs bool) *csvArithmetic {
	if depth > 64 || p.nodes > 256 {
		return nil
	}
	// A single prefix sign binds to the next primary, before any product.
	sign := ""
	if strings.HasPrefix(p.rest, "-") || strings.HasPrefix(p.rest, "+") {
		p.nodes++
		if p.nodes > 256 {
			return nil
		}
		sign = p.rest[:1]
		p.advance(1)
	}
	var left *csvArithmetic
	if call := csvNumberCall.FindStringSubmatch(p.rest); call != nil {
		p.advance(len(call[0]))
		left = p.numberFunction(strings.ToUpper(call[1]), depth, rhs)
		if left == nil {
			return nil
		}
	} else if strings.HasPrefix(p.rest, "(") {
		p.advance(1)
		left = p.numberExpression(1, depth+1, rhs)
		if left == nil || !strings.HasPrefix(p.rest, ")") {
			return nil
		}
		p.advance(1)
	} else if strings.HasPrefix(p.rest, "'") || strings.HasPrefix(p.rest, "{{") {
		value, err := p.simpleOperand("", "")
		if err != nil || value == nil || value.ref == nil {
			return nil
		}
		left = &csvArithmetic{ref: value.ref}
	} else {
		atom := csvNumericAtom.FindString(p.rest)
		if atom == "" {
			return nil
		}
		// On the right, missing operands must not consume a keyword as a
		// column. Keep the existing identifier rules for the left side.
		if rhs {
			switch strings.ToUpper(atom) {
			case "AND", "OR", "NOT", "NULL", "TRUE", "FALSE", "SELECT", "FROM", "WHERE",
				"BETWEEN", "ORDER", "BY", "LIMIT", "OFFSET", "IS", "IN", "LIKE", "UNION":
				return nil
			}
		}
		p.advance(len(atom))
		left = &csvArithmetic{}
		if atom[0] >= '0' && atom[0] <= '9' {
			left.literal = atom
		} else {
			left.column = csvColumn(atom)
		}
	}
	if sign != "" {
		left = &csvArithmetic{op: sign, left: left}
	}
	for len(p.rest) > 0 {
		if strings.HasPrefix(p.rest, "--") {
			return nil // never reinterpret SQL comments as two minus signs
		}
		op := p.rest[:1]
		precedence := 0
		switch op {
		case "+", "-":
			precedence = 1
		case "*", "/", "%":
			precedence = 2
		}
		if precedence < minPrecedence {
			break
		}
		p.nodes++
		p.advance(1)
		right := p.numberExpression(precedence+1, depth, rhs)
		if right == nil {
			return nil
		}
		left = &csvArithmetic{op: op, left: left, right: right}
	}
	return left
}

func (p *csvPredicateParser) numberFunction(name string, depth int, rhs bool) *csvArithmetic {
	switch name {
	case "EXTRACT":
		return p.extractTime()
	case "CHAR_LENGTH", "CHARACTER_LENGTH", "OCTET_LENGTH", "POSITION":
		return p.stringNumber(name, depth)
	}
	var args []*csvArithmetic
	for {
		p.nodes++
		var arg *csvArithmetic
		if literal := csvNullLiteral.FindString(p.rest); literal != "" {
			if p.nodes > 256 {
				return nil
			}
			p.advance(len(literal))
			arg = &csvArithmetic{op: "NULL"}
		} else {
			arg = p.numberExpression(1, depth+1, rhs)
			if arg == nil {
				return nil
			}
		}
		args = append(args, arg)
		if !strings.HasPrefix(p.rest, ",") {
			break
		}
		p.advance(1)
	}
	if !strings.HasPrefix(p.rest, ")") {
		return nil
	}
	p.advance(1)
	if name == "CEIL" {
		name = "CEILING"
	}
	switch name {
	case "ROUND":
		term := &csvArithmetic{op: name, args: args[:1]}
		if len(args) == 1 {
			return term
		}
		if len(args) != 2 {
			return nil
		}
		places := args[1]
		negative := places.op == "-"
		if (negative || places.op == "+") && places.right == nil {
			places = places.left
		}
		scale, err := strconv.Atoi(places.literal)
		if err != nil || scale > 18 {
			return nil
		}
		if negative {
			scale = -scale
		}
		term.scale = scale
		return term
	case "ABS", "CEILING", "FLOOR":
		if len(args) == 1 {
			return &csvArithmetic{op: name, args: args}
		}
	case "MOD":
		if len(args) == 2 {
			return &csvArithmetic{op: "%", left: args[0], right: args[1]}
		}
	case "NULLIF":
		if len(args) == 2 {
			return &csvArithmetic{op: name, args: args}
		}
	case "COALESCE":
		if len(args) >= 2 {
			return &csvArithmetic{op: name, args: args}
		}
	}
	return nil
}

// Do not let an exponent from a request or a CSV cell allocate an unbounded
// integer. Rat.SetString alone would also accept fractions and base prefixes.
var arithmeticDecimal = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[Ee][+-]?[0-9]{1,3})?$`)

func arithmeticValue(s string) *big.Rat {
	if len(s) > 512 || !arithmeticDecimal.MatchString(s) {
		return nil
	}
	value, _ := new(big.Rat).SetString(s)
	return value
}

func arithmeticCell(v models.CSVValue) *big.Rat {
	number, ok := v.JSON().(json.Number)
	if !ok {
		return nil
	}
	return arithmeticValue(number.String())
}

func (term *csvArithmetic) numericColumns(table models.CSVTable) bool {
	if term == nil {
		return true
	}
	if term.extract != nil {
		return term.extract.valid(table)
	}
	if term.column != "" {
		col := slices.Index(table.Columns, term.column)
		if col < 0 {
			return false
		}
		v, err := table.Operand(col, "0")
		return err == nil && arithmeticCell(v) != nil
	}
	for _, arg := range term.textArgs {
		if arg.column != "" && !table.TextColumn(slices.Index(table.Columns, arg.column)) {
			return false
		}
	}
	for _, arg := range term.args {
		if !arg.numericColumns(table) {
			return false
		}
	}
	return term.left.numericColumns(table) && term.right.numericColumns(table)
}

func (p csvPredicate) bindArithmetic(table models.CSVTable, meta requestMetadata) func([]string) csvTruth {
	// A typo or incompatible column is not a database NULL and must
	// never activate a fallback, a null test or its negation.
	if !p.arithmetic.numericColumns(table) || !p.rhs.numericColumns(table) {
		return func([]string) csvTruth { return csvUnknown }
	}
	evaluate := p.arithmetic.bind(table, meta)
	if p.op == "IS NULL" || p.op == "IS NOT NULL" {
		return func(row []string) csvTruth {
			if (evaluate(row) == nil) == (p.op == "IS NULL") {
				return csvTrue
			}
			return csvFalse
		}
	}
	if p.rhs != nil {
		return p.compareNumbers(evaluate, p.rhs.bind(table, meta))
	}
	unknown := func([]string) csvTruth { return csvUnknown }
	text, found := p.operandValue(meta)
	if !found {
		if p.op == csvSame {
			return p.compareNumbers(evaluate, func([]string) *big.Rat { return nil })
		}
		return unknown
	}
	bound := arithmeticValue(text)
	if bound == nil {
		return unknown
	}
	return p.compareNumbers(evaluate, func([]string) *big.Rat { return bound })
}

func (p csvPredicate) compareNumbers(left, right func([]string) *big.Rat) func([]string) csvTruth {
	return func(row []string) csvTruth {
		value, bound := left(row), right(row)
		if value == nil || bound == nil {
			return p.compareNulls(value == nil, bound == nil)
		}
		if csvCompare(value.Cmp(bound), p.op) {
			return csvTrue
		}
		return csvFalse
	}
}

func (term *csvArithmetic) bind(table models.CSVTable, meta requestMetadata) func([]string) *big.Rat {
	if term.extract != nil {
		return term.extract.bind(table)
	}
	if len(term.textArgs) > 0 {
		return term.bindStringNumber(table, meta)
	}
	if term.literal != "" || term.ref != nil {
		raw := term.literal
		if term.ref != nil {
			raw, _ = meta.lookup(*term.ref)
		}
		value := arithmeticValue(raw)
		return func([]string) *big.Rat { return value }
	}
	if term.op == "" {
		column := slices.Index(table.Columns, term.column)
		if column < 0 {
			return func([]string) *big.Rat { return nil }
		}
		return func(row []string) *big.Rat {
			return arithmeticCell(table.Cell(column, row[column]))
		}
	}
	if term.op == "NULL" {
		return func([]string) *big.Rat { return nil }
	}
	if term.op == "ROUND" {
		arg := term.args[0].bind(table, meta)
		// FloatString rounds exact fractions to nearest, with ties away
		// from zero. A negative scale rounds on the other side of the point.
		factor := big.NewRat(1, 1)
		for i := 0; i < -term.scale; i++ {
			factor.Mul(factor, big.NewRat(10, 1))
		}
		return func(row []string) *big.Rat {
			value := arg(row)
			if value == nil {
				return nil
			}
			if term.scale < 0 {
				value = new(big.Rat).Quo(value, factor)
			}
			rounded, _ := new(big.Rat).SetString(value.FloatString(max(0, term.scale)))
			return rounded.Mul(rounded, factor)
		}
	}
	if len(term.args) == 1 {
		arg := term.args[0].bind(table, meta)
		return func(row []string) *big.Rat {
			value := arg(row)
			if value == nil {
				return nil
			}
			if term.op == "ABS" {
				return new(big.Rat).Abs(value)
			}
			// The denominator is positive. Euclidean division rounds down
			// for negative numerators too, unlike truncation toward zero.
			whole := new(big.Int).Div(value.Num(), value.Denom())
			if term.op == "CEILING" && !value.IsInt() {
				whole.Add(whole, big.NewInt(1))
			}
			return new(big.Rat).SetInt(whole)
		}
	}
	if term.op == "NULLIF" {
		first := term.args[0].bind(table, meta)
		second := term.args[1].bind(table, meta)
		return func(row []string) *big.Rat {
			a := first(row)
			if a == nil {
				return nil
			}
			if b := second(row); b != nil && a.Cmp(b) == 0 {
				return nil
			}
			return a
		}
	}
	if term.op == "COALESCE" {
		args := make([]func([]string) *big.Rat, len(term.args))
		for i, arg := range term.args {
			args[i] = arg.bind(table, meta)
		}
		return func(row []string) *big.Rat {
			for _, eval := range args {
				if v := eval(row); v != nil {
					return v
				}
			}
			return nil
		}
	}
	left := term.left.bind(table, meta)
	if term.right == nil {
		if term.op == "+" {
			return left
		}
		return func(row []string) *big.Rat {
			if value := left(row); value != nil {
				return new(big.Rat).Neg(value)
			}
			return nil
		}
	}
	right := term.right.bind(table, meta)
	return func(row []string) *big.Rat {
		a, b := left(row), right(row)
		if a == nil || b == nil {
			return nil
		}
		// Leaf constants are shared across rows. Never mutate either operand.
		value := new(big.Rat)
		switch term.op {
		case "+":
			value.Add(a, b)
		case "-":
			value.Sub(a, b)
		case "*":
			value.Mul(a, b)
		case "/":
			if b.Sign() == 0 {
				return nil
			}
			value.Quo(a, b)
		case "%":
			if b.Sign() == 0 {
				return nil
			}
			// SQL MOD truncates the quotient toward zero, including for negative dividends.
			value.Quo(a, b)
			quotient := new(big.Int).Quo(value.Num(), value.Denom())
			value.Mul(value.SetInt(quotient), b)
			value.Sub(a, value)
		}
		// Bound the cost of multiplying long sequences of large exponents.
		if value.Num().BitLen() > 16384 || value.Denom().BitLen() > 16384 {
			return nil
		}
		return value
	}
}
