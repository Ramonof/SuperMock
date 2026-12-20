package rest

import (
	"strconv"
	"strings"

	"SuperStub/internal/dbsource"
)

// Numbers from requests may use signs or exponents. Bind the shortest exact
// decimal expansion rather than letting a driver guess a floating-point type.
// A value outside the driver's DECIMAL range becomes an SQL NULL.
func requestDecimal(raw, driver string) (csvPredicate, int, int) {
	null := csvPredicate{op: "NULL"}
	value := arithmeticValue(raw)
	if value == nil {
		return null, 1, 0
	}
	maxPrecision, maxScale := 38, 38
	switch driver {
	case "postgresql":
		maxPrecision, maxScale = 1000, 1000
	case "mysql":
		maxPrecision, maxScale = 65, 30
	}
	scale, exact := value.FloatPrec()
	if !exact || scale > maxScale {
		return null, 1, 0
	}
	decimal := value.FloatString(scale)
	whole, _, _ := strings.Cut(strings.TrimPrefix(decimal, "-"), ".")
	precision := max(1, len(strings.TrimLeft(whole, "0"))+scale)
	if precision > maxPrecision {
		return null, 1, 0
	}
	return csvPredicate{operand: decimal}, precision, scale
}

func (f csvFilter) databaseSelection(meta requestMetadata, driver, table string) dbsource.Selection {
	var sql strings.Builder
	var args []any
	bind := func(v any) {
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
	writeBound := func(n int, ref *templatePart) {
		if ref == nil {
			sql.WriteString(strconv.Itoa(n))
			return
		}
		bind(int64(n))
	}
	limit, offset := f.page(meta)
	if limit == 0 {
		return dbsource.Selection{Empty: true}
	}
	operand := func(p csvPredicate) {
		var v any = p.operand
		if p.op == "LIKE" {
			v = nil
			if pattern, ok := p.likePattern(meta, driver); ok {
				v = pattern
			}
		} else if p.op == "NULL" {
			v = nil
		} else if p.dynamicOperand() {
			if s, ok := p.operandValue(meta); ok {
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
		bind(v)
	}
	var writeNumber func(*csvArithmetic)
	writeNumber = func(term *csvArithmetic) {
		switch {
		case term.extract != nil:
			term.extract.write(&sql, driver)
		case len(term.textArgs) > 0:
			term.writeStringNumber(&sql, driver, operand)
		case term.literal != "" || term.ref != nil:
			// Preserve the literal's scale even next to an integer column.
			whole, fraction, _ := strings.Cut(term.literal, ".")
			param := csvPredicate{operand: term.literal}
			precision, scale := len(whole)+len(fraction), len(fraction)
			if term.ref != nil {
				raw, _ := meta.lookup(*term.ref)
				param, precision, scale = requestDecimal(raw, driver)
			}
			sql.WriteString("CAST(")
			operand(param)
			sql.WriteString(" AS DECIMAL(" + strconv.Itoa(precision) + "," + strconv.Itoa(scale) + "))")
		case term.op == "":
			sql.WriteString("t." + dbsource.QuoteIdentifier(driver, term.column.name()))
		case term.op == "NULL":
			// A typed NULL also works as the first operand of SQL Server NULLIF.
			sql.WriteString("CAST(NULL AS DECIMAL(1,0))")
		case term.op == "ROUND":
			sql.WriteString("ROUND(")
			if driver == "postgresql" {
				// PostgreSQL has no two-argument overload on double precision.
				sql.WriteString("CAST(")
			}
			writeNumber(term.args[0])
			switch driver {
			case "postgresql":
				sql.WriteString(" AS NUMERIC)")
			case "sqlserver":
				// ROUND retains the input precision. Give a possible carry
				// one more integral digit, e.g. for ROUND(5.75, -1).
				sql.WriteString(" + CAST(0 AS DECIMAL(1,0))")
			}
			sql.WriteString(", " + strconv.Itoa(term.scale) + ")")
		case len(term.args) > 0:
			// Function names are canonicalized by numberFunction, never
			// copied from a request or the original query.
			name := term.op
			if name == "CEILING" && driver == "oracle" {
				name = "CEIL"
			}
			sql.WriteString(name)
			sql.WriteByte('(')
			for i, arg := range term.args {
				if i > 0 {
					sql.WriteString(", ")
				}
				writeNumber(arg)
			}
			sql.WriteByte(')')
		case term.right == nil:
			sql.WriteByte('(')
			sql.WriteString(term.op)
			writeNumber(term.left)
			sql.WriteByte(')')
		case term.op == "%":
			// SQL Server spells MOD as %. Oracle returns the dividend for
			// MOD(x,0), so bind NULL for zero consistently on all drivers.
			if driver == "sqlserver" {
				sql.WriteByte('(')
			} else {
				sql.WriteString("MOD(")
			}
			writeNumber(term.left)
			if driver == "sqlserver" {
				sql.WriteString(" % ")
			} else {
				sql.WriteString(", ")
			}
			sql.WriteString("NULLIF(")
			writeNumber(term.right)
			sql.WriteString(", 0))")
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
		if p.op == "IS TRUE" || p.op == "IS FALSE" || p.op == "IS UNKNOWN" {
			writeSQLTruth(&sql, p, driver, write)
			return
		}
		if p.op == "EXISTS" {
			sql.WriteString("EXISTS (SELECT 1")
			if p.source {
				// The alias deliberately shadows the outer row in this subquery.
				sql.WriteString(" FROM " + table + " t")
			} else if driver == "oracle" {
				sql.WriteString(" FROM dual")
			}
			if p.left != nil {
				sql.WriteString(" WHERE ")
				write(p.left)
			}
			sql.WriteByte(')')
			return
		}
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
		writeLeft := func() {
			if p.columnText != nil {
				p.columnText.write(&sql, driver, operand)
			} else if p.arithmetic != nil {
				writeNumber(p.arithmetic)
			} else {
				sql.WriteString("t." + dbsource.QuoteIdentifier(driver, p.column.name()))
			}
		}
		writeRight := func() {
			if p.valueText != nil {
				p.valueText.write(&sql, driver, operand)
			} else if p.rhs != nil {
				writeNumber(p.rhs)
			} else {
				operand(*p)
			}
		}
		if p.op == csvSame && driver == "oracle" {
			// DECODE treats two NULLs as equal. Its first search value
			// determines conversion, so use the typed column in that slot.
			sql.WriteString("(DECODE(")
			writeRight()
			sql.WriteByte(',')
			writeLeft()
			sql.WriteString(",1,0) = 1)")
			return
		}
		if p.op == csvSame {
			sql.WriteByte('(')
		}
		writeLeft()
		op := p.op
		if op == csvSame && driver == "mysql" {
			op = "<=>"
		}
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
				if item.valueText != nil {
					item.valueText.write(&sql, driver, operand)
				} else if item.rhs != nil {
					writeNumber(item.rhs)
				} else {
					item.arithmetic = p.arithmetic
					operand(item)
				}
			}
			sql.WriteByte(')')
		default:
			sql.WriteByte(' ')
			writeRight()
			if p.op == csvSame {
				sql.WriteByte(')')
			}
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
		writeKey := func() {
			if key.expr != nil {
				writeNumber(key.expr)
				return
			}
			if key.text != nil {
				key.text.write(&sql, driver, operand)
				return
			}
			sql.WriteString("t." + dbsource.QuoteIdentifier(driver, key.column.name()))
		}
		emulate := driver == "mysql" || driver == "sqlserver"
		if key.nulls != "" && emulate {
			// Sort null and non-null groups independently of the value direction.
			// Render twice so every positional placeholder gets a matching argument.
			sql.WriteString("CASE WHEN ")
			writeKey()
			sql.WriteString(" IS NULL THEN 0 ELSE 1 END")
			if key.nulls == "LAST" {
				sql.WriteString(" DESC")
			}
			sql.WriteByte(',')
		}
		writeKey()
		if key.desc {
			sql.WriteString(" DESC")
		}
		if key.nulls != "" && !emulate {
			sql.WriteString(" NULLS " + key.nulls)
		}
	}
	if limit < 0 || limit > 10000 {
		limit = 10001
	}
	if driver == "sqlserver" || driver == "oracle" {
		if driver == "sqlserver" && len(f.order) == 0 {
			sql.WriteString(" ORDER BY (SELECT NULL)")
		}
		sql.WriteString(" OFFSET ")
		writeBound(offset, f.offsetRef)
		sql.WriteString(" ROWS FETCH NEXT ")
		writeBound(limit, f.limitRef)
		sql.WriteString(" ROWS ONLY")
	} else {
		sql.WriteString(" LIMIT ")
		writeBound(limit, f.limitRef)
		sql.WriteString(" OFFSET ")
		writeBound(offset, f.offsetRef)
	}
	return dbsource.Selection{Clause: sql.String(), Args: args}
}
