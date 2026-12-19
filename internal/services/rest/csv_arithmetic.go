package rest

import (
	"encoding/json"
	"math/big"
	"regexp"
	"slices"

	"SuperStub/internal/domain/models"
)

type csvArithmetic struct {
	op, column, literal string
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

func (p csvPredicate) bindArithmetic(table models.CSVTable, column int, meta requestMetadata) func([]string) csvTruth {
	unknown := func([]string) csvTruth { return csvUnknown }
	text := p.operand
	if p.ref != nil {
		var found bool
		text, found = meta.lookup(*p.ref)
		if !found {
			return unknown
		}
	}
	bound := arithmeticValue(text)
	if bound == nil {
		return unknown
	}
	term := p.arithmetic
	other := -1
	var constant *big.Rat
	if term.literal != "" {
		constant = arithmeticValue(term.literal)
		if constant == nil {
			return unknown
		}
	} else {
		other = slices.Index(table.Columns, term.column)
		if other < 0 {
			return unknown
		}
	}
	return func(row []string) csvTruth {
		left := arithmeticCell(table.Cell(column, row[column]))
		if left == nil {
			return csvUnknown
		}
		right := constant
		if other >= 0 {
			right = arithmeticCell(table.Cell(other, row[other]))
		}
		if right == nil {
			return csvUnknown
		}
		switch term.op {
		case "+":
			left.Add(left, right)
		case "-":
			left.Sub(left, right)
		case "*":
			left.Mul(left, right)
		case "/":
			if right.Sign() == 0 {
				return csvUnknown
			}
			left.Quo(left, right)
		}
		if csvCompare(left.Cmp(bound), p.op) {
			return csvTrue
		}
		return csvFalse
	}
}
