package rest

import (
	"strconv"
	"strings"

	"SuperStub/internal/dbsource"
)

func (f csvFilter) databaseSelection(meta requestMetadata, driver string) dbsource.Selection {
	var sql strings.Builder
	var args []any
	operand := func(p csvPredicate) {
		var v any = p.operand
		if p.op == "LIKE" {
			v = nil
			if pattern, ok := p.likePattern(meta, driver); ok {
				v = pattern
			}
		} else if p.op == "NULL" {
			v = nil
		} else if p.ref != nil {
			if s, ok := meta.lookup(*p.ref); ok {
				v = s
			} else {
				v = nil
			}
		}
		if p.arithmetic != nil {
			if raw, ok := v.(string); ok && arithmeticValue(raw) == nil {
				v = nil
			}
		}
		args = append(args, v)
		switch driver {
		case "mysql":
			sql.WriteByte('?')
		case "oracle":
			sql.WriteString(":" + strconv.Itoa(len(args)))
		case "sqlserver":
			sql.WriteString("@p" + strconv.Itoa(len(args)))
		default:
			sql.WriteByte('$')
			sql.WriteString(strconv.Itoa(len(args)))
		}
	}
	var writeNumber func(*csvArithmetic)
	writeNumber = func(term *csvArithmetic) {
		switch {
		case term.literal != "":
			// Preserve the literal's scale even next to an integer column.
			whole, fraction, _ := strings.Cut(term.literal, ".")
			sql.WriteString("CAST(")
			operand(csvPredicate{operand: term.literal})
			sql.WriteString(" AS DECIMAL(" + strconv.Itoa(len(whole)+len(fraction)) + "," + strconv.Itoa(len(fraction)) + "))")
		case term.op == "":
			sql.WriteString("t." + dbsource.QuoteIdentifier(driver, term.column))
		default:
			sql.WriteByte('(')
			writeNumber(term.left)
			if term.op == "/" {
				// Promote integer division and keep zero divisors UNKNOWN under NOT.
				sql.WriteString(" * 1.0 / NULLIF(")
				writeNumber(term.right)
				sql.WriteString(", 0)")
			} else {
				sql.WriteString(" " + term.op + " ")
				writeNumber(term.right)
			}
			sql.WriteByte(')')
		}
	}
	var write func(*csvPredicate)
	write = func(p *csvPredicate) {
		if p.left != nil {
			sql.WriteByte('(')
			if p.op == "NOT" {
				sql.WriteString("NOT ")
			}
			write(p.left)
			if p.right != nil {
				sql.WriteString(" " + p.op + " ")
				write(p.right)
			}
			sql.WriteByte(')')
			return
		}
		if p.arithmetic != nil {
			writeNumber(p.arithmetic)
		} else {
			sql.WriteString("t." + dbsource.QuoteIdentifier(driver, p.column))
		}
		op := p.op
		if op == "==" {
			op = "="
		}
		sql.WriteString(" " + op)
		switch op {
		case "IS NULL", "IS NOT NULL":
		case "IN":
			sql.WriteString(" (")
			for i, item := range p.list {
				if i > 0 {
					sql.WriteByte(',')
				}
				operand(item)
			}
			sql.WriteByte(')')
		default:
			sql.WriteByte(' ')
			if p.rhs != nil {
				writeNumber(p.rhs)
				return
			}
			operand(*p)
			if op == "LIKE" {
				sql.WriteString(" ESCAPE '!'")
			}
		}
	}
	if f.predicate != nil {
		sql.WriteString(" WHERE ")
		write(f.predicate)
	}
	for i, key := range f.order {
		if i == 0 {
			sql.WriteString(" ORDER BY ")
		} else {
			sql.WriteByte(',')
		}
		sql.WriteString("t." + dbsource.QuoteIdentifier(driver, key.column))
		if key.desc {
			sql.WriteString(" DESC")
		}
	}
	limit := f.limit
	if limit < 0 || limit > 10000 {
		limit = 10001
	}
	if driver == "sqlserver" || driver == "oracle" {
		if limit == 0 {
			return dbsource.Selection{Empty: true}
		}
		if driver == "sqlserver" && len(f.order) == 0 {
			sql.WriteString(" ORDER BY (SELECT NULL)")
		}
		sql.WriteString(" OFFSET " + strconv.Itoa(f.offset) + " ROWS FETCH NEXT " + strconv.Itoa(limit) + " ROWS ONLY")
	} else {
		sql.WriteString(" LIMIT " + strconv.Itoa(limit) + " OFFSET " + strconv.Itoa(f.offset))
	}
	return dbsource.Selection{Clause: sql.String(), Args: args}
}
