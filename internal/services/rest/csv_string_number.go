package rest

import (
	"math/big"
	"slices"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

// A numeric function can take a text column or a bound value, optionally
// transformed by the same text functions used in string comparisons.
func (p *csvPredicateParser) stringArgument(depth int) *csvPredicate {
	p.nodes++
	if depth > 64 || p.nodes > 256 {
		return nil
	}
	ops, err := p.textCalls(depth)
	if err != nil {
		return nil
	}
	var arg *csvPredicate
	switch {
	case strings.HasPrefix(p.rest, "'"), strings.HasPrefix(p.rest, "{{"):
		arg, err = p.simpleOperand("", "")
		if err != nil || arg == nil {
			return nil
		}
	case csvNullLiteral.MatchString(p.rest):
		p.advance(4)
		arg = &csvPredicate{op: "NULL"}
	default:
		col := csvTextColumn.FindString(p.rest)
		if col == "" || strings.EqualFold(col, "true") || strings.EqualFold(col, "false") {
			return nil
		}
		p.advance(len(col))
		arg = &csvPredicate{column: csvColumn(col)}
	}
	if p.closeCalls(ops) != nil {
		return nil
	}
	arg.valueOps = ops
	return arg
}

func (p *csvPredicateParser) stringNumber(name string, depth int) *csvArithmetic {
	arg := p.stringArgument(depth + 1)
	if arg == nil || !strings.HasPrefix(p.rest, ")") {
		return nil
	}
	p.advance(1)
	if name == "CHARACTER_LENGTH" {
		name = "CHAR_LENGTH"
	}
	return &csvArithmetic{op: name, textArgs: []*csvPredicate{arg}}
}

func (arg *csvPredicate) bindString(table models.CSVTable, meta requestMetadata) func([]string) (string, bool) {
	if arg.column == "" {
		value, ok := arg.operandValue(meta)
		value = arg.valueOps.apply(value)
		return func([]string) (string, bool) { return value, ok && arg.op != "NULL" }
	}
	col := slices.Index(table.Columns, arg.column)
	return func(row []string) (string, bool) {
		v := table.Cell(col, row[col])
		if v.Null() {
			return "", false
		}
		return arg.valueOps.apply(v.Text()), true
	}
}

func (term *csvArithmetic) bindStringNumber(table models.CSVTable, meta requestMetadata) func([]string) *big.Rat {
	value := term.textArgs[0].bindString(table, meta)
	return func(row []string) *big.Rat {
		s, ok := value(row)
		if !ok {
			return nil
		}
		n := len(s)
		if term.op == "CHAR_LENGTH" {
			n = utf8.RuneCountInString(s)
		}
		return big.NewRat(int64(n), 1)
	}
}

func (term *csvArithmetic) writeStringNumber(sql *strings.Builder, driver string, operand func(csvPredicate)) {
	arg := term.textArgs[0]
	writeArg := func() {
		arg.valueOps.write(sql, func() {
			if arg.column != "" {
				sql.WriteString("t." + dbsource.QuoteIdentifier(driver, arg.column))
			} else {
				operand(*arg)
			}
		})
	}
	name := term.op
	switch driver {
	case "sqlserver":
		if name == "CHAR_LENGTH" {
			// LEN ignores trailing spaces. Count a sentinel too, using a
			// supplementary-character collation to count UTF-16 pairs once.
			sql.WriteString("(LEN(CAST(")
			writeArg()
			sql.WriteString(" AS nvarchar(max)) COLLATE Latin1_General_100_CI_AS_SC + N'.') - 1)")
			return
		}
		name = "DATALENGTH"
	case "oracle":
		if name == "CHAR_LENGTH" {
			name = "LENGTH4"
		} else {
			name = "LENGTHB"
		}
	}
	sql.WriteString(name + "(")
	writeArg()
	sql.WriteByte(')')
}
