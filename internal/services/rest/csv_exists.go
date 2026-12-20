package rest

import (
	"errors"
	"regexp"
	"strings"

	"SuperStub/internal/domain/models"
)

var csvExistsStart = regexp.MustCompile(`(?i)^EXISTS\s*\(\s*SELECT\s+(?:1\b|\*)`)
var csvExistsSource = regexp.MustCompile(`(?i)^FROM\s+data\b`)

// "data" always refers to the source attached to the stub. Never take a
// relation, projection, or raw SQL fragment from the filter or request.
func (p *csvPredicateParser) exists(depth int) (*csvPredicate, error) {
	node := &csvPredicate{op: "EXISTS"}
	if prefix := csvExistsSource.FindString(p.rest); prefix != "" {
		node.source = true
		p.advance(len(prefix))
	}
	if p.keyword("WHERE") {
		p.advance(len("WHERE"))
		inner, err := p.expression(1, depth+1)
		if err != nil {
			return nil, err
		}
		node.left = inner
	}
	if !strings.HasPrefix(p.rest, ")") {
		return nil, errors.New("expected EXISTS (SELECT 1 [FROM data] [WHERE condition])")
	}
	p.advance(1)
	return node, nil
}

func (p csvPredicate) bindExists(table models.CSVTable, meta requestMetadata) func([]string) csvTruth {
	match := func([]string) csvTruth { return csvTrue }
	if p.left != nil {
		match = p.left.bind(table, meta)
	}
	// A WHERE expression that is UNKNOWN yields no row. EXISTS itself
	// always returns a boolean, including when it appears under NOT.
	if !p.source {
		return func(row []string) csvTruth {
			if match(row) == csvTrue {
				return csvTrue
			}
			return csvFalse
		}
	}
	// An uncorrelated subquery needs just one scan per request. The outer
	// predicate, sorting and pagination must not limit this snapshot.
	result := csvFalse
	for _, row := range table.Rows {
		if match(row) == csvTrue {
			result = csvTrue
			break
		}
	}
	return func([]string) csvTruth { return result }
}
