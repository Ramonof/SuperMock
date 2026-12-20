package rest

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// A column called "limit" or "offset" can still start a comparison.
var csvPageStart = regexp.MustCompile(`(?i)^(?:LIMIT|OFFSET)\s+(?:[0-9]|\{\{)`)
var csvPageNumber = regexp.MustCompile(`^[0-9]+`)

func (p *csvPredicateParser) pageBound(keyword string, fallback int) (int, *templatePart, error) {
	if !p.keyword(keyword) {
		return fallback, nil, nil
	}
	p.advance(len(keyword))
	if digits := csvPageNumber.FindString(p.rest); digits != "" {
		n, err := strconv.Atoi(digits)
		if err != nil {
			return 0, nil, errors.New("invalid CSV limit or offset")
		}
		p.advance(len(digits))
		return n, nil, nil
	}
	expr, ok := strings.CutPrefix(p.rest, "{{")
	if !ok {
		return 0, nil, errors.New("expected a non-negative integer or request field after " + keyword)
	}
	tail, err := csvFieldTail(expr)
	if err != nil {
		return 0, nil, err
	}
	ref, err := csvReference(expr[:len(expr)-len(tail)-2])
	if err != nil {
		return 0, nil, err
	}
	p.advance(len(p.rest) - len(tail))
	return fallback, ref, nil
}

func (f csvFilter) bodyFields() csvBodyFields {
	return f.predicate.bodyFields() | csvFieldBody(f.limitRef) | csvFieldBody(f.offsetRef)
}

// Do not allow missing or malformed input to silently drop a bound. Filters
// are shared by concurrent Runner requests, so resolve on a value copy.
func (f csvFilter) page(meta requestMetadata) (int, int) {
	for _, bound := range []struct {
		ref  *templatePart
		dest *int
	}{{f.limitRef, &f.limit}, {f.offsetRef, &f.offset}} {
		if bound.ref == nil {
			continue
		}
		raw, ok := meta.lookup(*bound.ref)
		if !ok || raw == "" || len(raw) > 19 || len(csvPageNumber.FindString(raw)) != len(raw) {
			return 0, 0
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return 0, 0
		}
		*bound.dest = n
	}
	return f.limit, f.offset
}
