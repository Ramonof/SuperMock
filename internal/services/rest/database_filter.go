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
		if p.op == "NULL" {
			v = nil
		} else if p.ref != nil {
			if s, ok := meta.lookup(*p.ref); ok {
				v = s
			} else {
				v = nil
			}
		}
		args = append(args, v)
		if driver == "mysql" {
			sql.WriteByte('?')
		} else {
			sql.WriteByte('$')
			sql.WriteString(strconv.Itoa(len(args)))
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
		sql.WriteString("t." + dbsource.QuoteIdentifier(driver, p.column))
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
			operand(*p)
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
	sql.WriteString(" LIMIT " + strconv.Itoa(limit) + " OFFSET " + strconv.Itoa(f.offset))
	return dbsource.Selection{Clause: sql.String(), Args: args}
}
