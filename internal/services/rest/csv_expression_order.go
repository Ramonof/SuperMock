package rest

import (
	"errors"
	"math/big"
	"slices"
	"strings"

	"SuperStub/internal/domain/models"
)

type csvSortKey struct {
	nulls  string
	column string
	ops    csvTextOps
	expr   *csvArithmetic
	desc   bool
}

func (p *csvPredicateParser) sortKey() (csvSortKey, error) {
	var key csvSortKey
	if csvTextCall.MatchString(p.rest) {
		ops, err := p.textCalls(0)
		if err != nil {
			return key, err
		}
		col := csvTextColumn.FindString(p.rest)
		if col == "" {
			return key, errors.New("expected a column in ORDER BY text function")
		}
		p.advance(len(col))
		if err = p.closeCalls(ops); err != nil {
			return key, err
		}
		key.column, key.ops = csvColumn(col), ops
	} else {
		term := p.numberExpression(1, 0, false)
		if term == nil || !term.hasColumn() {
			return key, errors.New("ORDER BY requires an expression referencing a column")
		}
		if term.op == "" {
			key.column = term.column
		} else {
			key.expr = term
		}
	}
	m := csvOrderModifiers.FindStringSubmatch(p.rest)
	p.advance(len(m[0]))
	key.desc, key.nulls = strings.EqualFold(m[1], "DESC"), strings.ToUpper(m[2])
	return key, nil
}

func (key csvSortKey) valid(table models.CSVTable) bool {
	if key.expr != nil {
		return key.expr.numericColumns(table)
	}
	col := slices.Index(table.Columns, key.column)
	return col >= 0 && (len(key.ops) == 0 || table.TextColumn(col))
}

type csvOrderValue struct {
	row    []string
	cell   models.CSVValue
	number *big.Rat
}

func (key csvSortKey) compare(a, b csvOrderValue) int {
	aNull, bNull := a.cell.Null(), b.cell.Null()
	if key.expr != nil {
		aNull, bNull = a.number == nil, b.number == nil
	}
	if aNull || bNull {
		if aNull == bNull {
			return 0
		}
		// The local default is NULLS LAST ascending and NULLS FIRST descending.
		first := key.nulls == "FIRST" || key.nulls == "" && key.desc
		if first == aNull {
			return -1
		}
		return 1
	}
	var cmp int
	if key.expr != nil {
		cmp = a.number.Cmp(b.number)
	} else {
		cmp = a.cell.Compare(b.cell)
	}
	if key.desc {
		return -cmp
	}
	return cmp
}

// Resolve ties one key at a time. An expression is evaluated at most once
// per row and key, without retaining a matrix of arbitrary-precision values.
func (f csvFilter) sortRows(table models.CSVTable, meta requestMetadata, rows [][]string) {
	if len(f.order) == 0 || len(rows) < 2 {
		return
	}
	items := make([]csvOrderValue, len(rows))
	for i, row := range rows {
		items[i].row = row
	}
	groups := [][2]int{{0, len(rows)}}
	for k, key := range f.order {
		col := slices.Index(table.Columns, key.column)
		var number func([]string) *big.Rat
		if key.expr != nil {
			number = key.expr.bind(table, meta)
		}
		var next [][2]int
		for _, span := range groups {
			group := items[span[0]:span[1]]
			for i := range group {
				row := group[i].row
				group[i] = csvOrderValue{row: row}
				if number != nil {
					group[i].number = number(row)
				} else {
					group[i].cell = key.ops.cell(table, col, row)
				}
			}
			slices.SortStableFunc(group, key.compare)
			if k == len(f.order)-1 {
				continue
			}
			for start := 0; start < len(group); {
				end := start + 1
				for end < len(group) && key.compare(group[start], group[end]) == 0 {
					end++
				}
				if end-start > 1 {
					next = append(next, [2]int{span[0] + start, span[0] + end})
				}
				start = end
			}
		}
		if len(next) == 0 {
			break
		}
		groups = next
	}
	for i, item := range items {
		rows[i] = item.row
	}
}
