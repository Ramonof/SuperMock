package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/wireregex"
)

type jsonBodyPattern struct {
	source      string
	expected    any
	ignoreExtra bool
	ignoreOrder bool
}

func newJSONBodyPattern(raw json.RawMessage) (*jsonBodyPattern, error) {
	source := string(raw)
	if raw[0] == '"' {
		if err := json.Unmarshal(raw, &source); err != nil {
			return nil, err
		}
	}
	expected, err := parseJSONBody([]byte(source), true)
	if err != nil {
		return nil, err
	}
	return &jsonBodyPattern{source: source, expected: expected}, nil
}

func parseJSONBody(data []byte, expected bool) (any, error) {
	if !utf8.Valid(data) || !json.Valid(data) {
		return nil, errors.New("expected a single UTF-8 JSON value")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return normalizeJSONBody(value, expected)
}

func normalizeJSONBody(value any, expected bool) (any, error) {
	switch v := value.(type) {
	case json.Number:
		return normalizeDecimal(v)
	case string:
		if expected && (strings.Contains(v, "${json-unit.") || strings.Contains(v, "#{json-unit.")) {
			return compileJSONPlaceholder(v)
		}
	case []any:
		for i, item := range v {
			normalized, err := normalizeJSONBody(item, expected)
			if err != nil {
				return nil, err
			}
			v[i] = normalized
		}
	case map[string]any:
		for key, item := range v {
			normalized, err := normalizeJSONBody(item, expected)
			if err != nil {
				return nil, err
			}
			v[key] = normalized
		}
	}
	return value, nil
}

type jsonPlaceholder string

func compileJSONPlaceholder(source string) (any, error) {
	token := strings.TrimPrefix(source, "#")
	if token != source {
		token = "$" + token
	}
	switch token {
	case "${json-unit.ignore}", "${json-unit.any-string}", "${json-unit.any-number}", "${json-unit.any-boolean}":
		return jsonPlaceholder(token), nil
	}
	if expression, ok := strings.CutPrefix(token, "${json-unit.regex}"); ok {
		return wireregex.CompileFull(expression)
	}
	return nil, errors.New("unsupported JSON placeholder")
}

func (p *jsonBodyPattern) matchesValue(expected, actual any) bool {
	switch v := expected.(type) {
	case jsonPlaceholder:
		switch v {
		case "${json-unit.any-string}":
			_, ok := actual.(string)
			return ok
		case "${json-unit.any-number}":
			_, ok := actual.(decimal)
			return ok
		case "${json-unit.any-boolean}":
			_, ok := actual.(bool)
			return ok
		default: // json-unit.ignore accepts any present value, including null.
			return true
		}
	case *wireregex.FullPattern:
		s, ok := actual.(string)
		return ok && v.MatchString(s)
	case []any:
		items, ok := actual.([]any)
		if !ok || len(items) < len(v) || (!p.ignoreExtra && len(items) != len(v)) {
			return false
		}
		if p.ignoreOrder {
			return p.matchesUnordered(v, items)
		}
		for i, item := range v {
			if !p.matchesValue(item, items[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		fields, ok := actual.(map[string]any)
		if !ok || (!p.ignoreExtra && len(fields) != len(v)) {
			return false
		}
		for key, item := range v {
			if field, present := fields[key]; !present || !p.matchesValue(item, field) {
				return false
			}
		}
		return true
	default:
		return expected == actual
	}
}

// Keep the significant digits and exponent separate. Expanding 1e999999
// or converting it to a float would make comparison expensive or lossy.
type decimal struct{ digits, exponent string }

func normalizeDecimal(number json.Number) (decimal, error) {
	mantissa := number.String()
	var exponent big.Int
	if i := strings.IndexAny(mantissa, "eE"); i >= 0 {
		power := mantissa[i+1:]
		if len(strings.TrimLeft(power, "+-0")) > 1024 {
			return decimal{}, errors.New("JSON exponent exceeds 1024 significant digits")
		}
		exponent.SetString(power, 10)
		mantissa = mantissa[:i]
	}
	unsigned := strings.TrimPrefix(mantissa, "-")
	fractionLen := 0
	if i := strings.IndexByte(unsigned, '.'); i >= 0 {
		fractionLen = len(unsigned) - i - 1
		unsigned = unsigned[:i] + unsigned[i+1:]
	}
	digits := strings.TrimLeft(unsigned, "0")
	if digits == "" {
		return decimal{}, nil
	}
	significant := strings.TrimRight(digits, "0")
	exponent.Add(&exponent, big.NewInt(int64(len(digits)-len(significant)-fractionLen)))
	if mantissa[0] == '-' {
		significant = "-" + significant
	}
	return decimal{significant, exponent.String()}, nil
}
