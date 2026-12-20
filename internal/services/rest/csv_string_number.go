package rest

import (
	"math/big"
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
	if arg == nil {
		return nil
	}
	args := []*csvPredicate{arg}
	if name == "POSITION" {
		if !p.keyword("IN") {
			return nil
		}
		p.advance(2)
		haystack := p.stringArgument(depth + 1)
		if haystack == nil {
			return nil
		}
		args = append(args, haystack)
	}
	if !strings.HasPrefix(p.rest, ")") {
		return nil
	}
	p.advance(1)
	if name == "CHARACTER_LENGTH" {
		name = "CHAR_LENGTH"
	}
	if name == "BIT_LENGTH" {
		// Lower once for both CSV and external drivers. Count bytes in
		// the value's own encoding, including SQL Server's UTF-16 strings.
		return &csvArithmetic{op: "*", left: &csvArithmetic{op: "OCTET_LENGTH", textArgs: args}, right: &csvArithmetic{literal: "8"}}
	}
	return &csvArithmetic{op: name, textArgs: args}
}

func (arg *csvPredicate) bindString(table models.CSVTable, meta requestMetadata) func([]string) (string, bool) {
	if arg.column == "" {
		value, ok := arg.operandValue(meta)
		value = arg.valueOps.apply(value)
		return func([]string) (string, bool) { return value, ok && arg.op != "NULL" }
	}
	col := arg.column.index(table)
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
	if term.op == "POSITION" {
		haystack := term.textArgs[1].bindString(table, meta)
		return func(row []string) *big.Rat {
			needle, ok := value(row)
			if !ok {
				return nil
			}
			s, ok := haystack(row)
			if !ok {
				return nil
			}
			// Index is a byte offset. SQL counts characters starting at one.
			index := strings.Index(s, needle)
			if index < 0 {
				return new(big.Rat)
			}
			return big.NewRat(int64(1+utf8.RuneCountInString(s[:index])), 1)
		}
	}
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
	writeArg := func(index int) {
		arg := term.textArgs[index]
		arg.valueOps.write(sql, driver, operand, func() {
			if arg.column != "" {
				sql.WriteString("t." + dbsource.QuoteIdentifier(driver, arg.column.name()))
			} else {
				operand(*arg)
			}
		})
	}
	if term.op == "POSITION" {
		writePosition(sql, driver, writeArg)
		return
	}
	name := term.op
	switch driver {
	case "sqlserver":
		if name == "CHAR_LENGTH" {
			// LEN ignores trailing spaces. Count a sentinel too, using a
			// supplementary-character collation to count UTF-16 pairs once.
			sql.WriteString("(LEN(CAST(")
			writeArg(0)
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
	writeArg(0)
	sql.WriteByte(')')
}

// POSITION(needle IN haystack) swaps the argument order on PostgreSQL
// and Oracle. Emit placeholders in SQL order as well as identifiers.
func writePosition(sql *strings.Builder, driver string, writeArg func(int)) {
	switch driver {
	case "sqlserver":
		sql.WriteString("CHARINDEX(")
		for i := range 2 {
			if i > 0 {
				sql.WriteString(", ")
			}
			sql.WriteString("CAST(")
			writeArg(i)
			sql.WriteString(" AS nvarchar(max)) COLLATE Latin1_General_100_CS_AS_SC")
		}
	case "mysql":
		sql.WriteString("LOCATE(")
		for i := range 2 {
			if i > 0 {
				sql.WriteString(", ")
			}
			sql.WriteString("CONVERT(")
			writeArg(i)
			sql.WriteString(" USING utf8mb4) COLLATE utf8mb4_bin")
		}
	default:
		if driver == "oracle" {
			sql.WriteString("INSTR4(")
		} else {
			sql.WriteString("STRPOS(")
		}
		writeArg(1)
		sql.WriteString(", ")
		writeArg(0)
	}
	sql.WriteByte(')')
}
