package rest

import (
	"math/big"
	"slices"

	"SuperStub/internal/domain/models"
)

// Split a numeric IN list into a searchable set of constant values and
// expressions that depend on the current row. A NULL makes a miss UNKNOWN,
// but must not mask any later equality.
func (p csvPredicate) bindNumericList(table models.CSVTable, meta requestMetadata) func([]string) csvTruth {
	if !p.arithmetic.numericColumns(table) {
		return func([]string) csvTruth { return csvUnknown }
	}
	left := p.arithmetic.bind(table, meta)
	var constants []*big.Rat
	var expressions []func([]string) *big.Rat
	miss := csvFalse
	for _, item := range p.list {
		if item.rhs != nil {
			if !item.rhs.numericColumns(table) {
				miss = csvUnknown
				continue
			}
			eval := item.rhs.bind(table, meta)
			if item.rhs.hasColumn() {
				expressions = append(expressions, eval)
			} else if v := eval(nil); v != nil {
				constants = append(constants, v)
			} else {
				miss = csvUnknown
			}
			continue
		}
		raw, ok := item.operandValue(meta)
		if n := arithmeticValue(raw); ok && item.op != "NULL" && n != nil {
			constants = append(constants, n)
		} else {
			miss = csvUnknown
		}
	}
	slices.SortFunc(constants, (*big.Rat).Cmp)
	return func(row []string) csvTruth {
		v := left(row)
		if v == nil {
			return csvUnknown
		}
		if _, ok := slices.BinarySearchFunc(constants, v, (*big.Rat).Cmp); ok {
			return csvTrue
		}
		result := miss
		for _, eval := range expressions {
			if n := eval(row); n == nil {
				result = csvUnknown
			} else if v.Cmp(n) == 0 {
				return csvTrue
			}
		}
		return result
	}
}
