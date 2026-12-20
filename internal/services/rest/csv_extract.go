package rest

import (
	"math/big"
	"regexp"
	"slices"
	"strings"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

type csvExtract struct{ field, column string }

var csvExtractArg = regexp.MustCompile(`(?i)^(YEAR|MONTH|DAY|HOUR|MINUTE|SECOND)\s+FROM\s+(` + csvIdentifier + `)\s*\)`)

func (p *csvPredicateParser) extractTime() *csvArithmetic {
	m := csvExtractArg.FindStringSubmatch(p.rest)
	if m == nil {
		return nil
	}
	p.advance(len(m[0]))
	return &csvArithmetic{op: "EXTRACT", extract: &csvExtract{field: strings.ToUpper(m[1]), column: csvColumn(m[2])}}
}

func (e *csvExtract) valid(table models.CSVTable) bool {
	day, clock := table.TemporalColumn(slices.Index(table.Columns, e.column))
	switch e.field {
	case "YEAR", "MONTH", "DAY":
		return day
	default:
		return clock
	}
}

func (e *csvExtract) bind(table models.CSVTable) func([]string) *big.Rat {
	col := slices.Index(table.Columns, e.column)
	return func(row []string) *big.Rat {
		cell := table.Cell(col, row[col])
		if cell.Null() {
			return nil
		}
		// Preserve the parsed wall clock, including any explicit zone offset.
		t := cell.Time()
		var n int
		switch e.field {
		case "YEAR":
			n = t.Year()
		case "MONTH":
			n = int(t.Month())
		case "DAY":
			n = t.Day()
		case "HOUR":
			n = t.Hour()
		case "MINUTE":
			n = t.Minute()
		case "SECOND":
			return big.NewRat(int64(t.Second())*1e9+int64(t.Nanosecond()), 1e9)
		}
		return big.NewRat(int64(n), 1)
	}
}

func (e *csvExtract) write(sql *strings.Builder, driver string) {
	value := "t." + dbsource.QuoteIdentifier(driver, e.column)
	// DATEPART and MySQL EXTRACT(SECOND) report integral seconds.
	// Add the fractional part with exact decimal arithmetic.
	if driver == "sqlserver" {
		if e.field == "SECOND" {
			sql.WriteString("(DATEPART(SECOND, " + value + ") + DATEPART(NANOSECOND, " + value + ") * 0.000000001)")
		} else {
			sql.WriteString("DATEPART(" + e.field + ", " + value + ")")
		}
		return
	}
	if driver == "mysql" && e.field == "SECOND" {
		sql.WriteString("(SECOND(" + value + ") + MICROSECOND(" + value + ") * 0.000001)")
		return
	}
	sql.WriteString("EXTRACT(" + e.field + " FROM " + value + ")")
}
