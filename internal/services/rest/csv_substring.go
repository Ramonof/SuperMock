package rest

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// SQL counts characters from one. A missing FOR runs to the end of the text.
type csvSubstring struct{ start, length int }

var csvSubstringBounds = regexp.MustCompile(`(?i)^FROM\s+([+-]?[0-9]+)(?:\s+FOR\s+([+]?[0-9]+))?\s*\)`)

func (p *csvPredicateParser) substringBounds() (*csvSubstring, error) {
	m := csvSubstringBounds.FindStringSubmatch(p.rest)
	if m == nil {
		return nil, errors.New("expected SUBSTRING(text FROM start [FOR length])")
	}
	start, err := strconv.ParseInt(m[1], 10, 32)
	if err != nil {
		return nil, errors.New("invalid SUBSTRING start")
	}
	length := int64(-1)
	if m[2] != "" {
		length, err = strconv.ParseInt(m[2], 10, 32)
		if err != nil {
			return nil, errors.New("invalid SUBSTRING length")
		}
		// Intersect the requested interval with the positive positions before
		// translating to dialects that count backwards for a negative start.
		if start < 1 {
			length = max(0, length+start-1)
		}
	}
	p.advance(len(m[0]))
	return &csvSubstring{int(max(1, start)), int(length)}, nil
}

func (s csvSubstring) apply(value string) string {
	// Find byte offsets without allocating a rune slice for every source row.
	first, pos := len(value), 1
	for i := range value {
		if pos == s.start {
			first = i
		}
		if s.length >= 0 && pos-s.start == s.length {
			return value[first:i]
		}
		pos++
	}
	return value[first:]
}

func (s csvSubstring) open(sql *strings.Builder, driver string) {
	switch driver {
	case "oracle":
		sql.WriteString("SUBSTR4(")
	case "sqlserver":
		sql.WriteString("SUBSTRING(CAST(")
	default:
		sql.WriteString("SUBSTRING(")
	}
}

func (s csvSubstring) close(sql *strings.Builder, driver string) {
	if driver == "sqlserver" {
		// SC counts supplementary Unicode characters as one, including emoji.
		sql.WriteString(" AS nvarchar(max)) COLLATE Latin1_General_100_CS_AS_SC")
		if s.length < 0 {
			s.length = 2147483647
		}
	}
	sql.WriteString(", " + strconv.Itoa(s.start))
	if s.length >= 0 {
		sql.WriteString(", " + strconv.Itoa(s.length))
	}
	sql.WriteByte(')')
}
