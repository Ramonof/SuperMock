package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/ohler55/ojg/jp"
	"github.com/ohler55/ojg/oj"
)

type jsonPathPattern struct {
	source  json.RawMessage
	expr    jp.Expr
	value   *BodyMatcher
	numeric bool
}

func newJSONPathPattern(raw json.RawMessage) (*jsonPathPattern, error) {
	var source string
	var matcher *BodyMatcher
	expression := raw
	if raw[0] == '{' {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, err
		}
		expression = fields["expression"]
		delete(fields, "expression")
		if fields["matchesJsonPath"] != nil || fields["binaryEqualTo"] != nil || fields["equalToXml"] != nil || fields["matchesXPath"] != nil {
			return nil, errors.New("JSONPath submatch requires a string or JSON condition")
		}
		if len(fields) > 0 {
			condition, err := json.Marshal(fields)
			if err != nil {
				return nil, err
			}
			matcher = &BodyMatcher{}
			if fields["equalToJson"] != nil {
				if err := json.Unmarshal(condition, matcher); err != nil {
					return nil, err
				}
			} else {
				remaining := 256
				if err := matcher.text.decode(condition, 0, &remaining, jsonPathValue); err != nil {
					return nil, err
				}
			}
		}
	}
	if json.Unmarshal(expression, &source) != nil || !strings.HasPrefix(source, "$") {
		return nil, errors.New("matchesJsonPath requires an expression starting with $")
	}
	expr, err := jp.ParseString(source)
	if err != nil {
		return nil, err
	}
	return &jsonPathPattern{source: bytes.Clone(raw), expr: expr, value: matcher, numeric: matcher != nil && matcher.text.usesNumbers()}, nil
}

func parsePathDocument(body []byte) (any, error) {
	if !utf8.Valid(body) || !json.Valid(body) {
		return nil, errors.New("expected a single UTF-8 JSON value")
	}
	return oj.Parse(body)
}

func (p *jsonPathPattern) matches(doc any) bool {
	if p.value != nil {
		return p.matchesSelection(doc)
	}
	result, found := p.expr.FirstFound(doc)
	if !found || !p.expr.Normal() {
		// A wildcard, filter or recursive descent returns a node list. One
		// selected node makes that list nonempty even if the node is null.
		return found
	}
	switch value := result.(type) {
	case []any:
		return len(value) != 0
	case map[string]any:
		return len(value) != 0
	default:
		return result != nil
	}
}

func (p *jsonPathPattern) matchesSelection(doc any) bool {
	var selection any
	if p.expr.Normal() {
		selection, _ = p.expr.FirstFound(doc)
	} else {
		matches := p.expr.Get(doc)
		if matches == nil {
			matches = []any{}
		}
		selection = matches
	}
	return p.matchesSelectedValue(selection)
}

// Use the usual JSONPath engine to evaluate filters, then compare the original
// decimal at each selected location without a floating-point conversion.
func (p *jsonPathPattern) matchesNumbers(doc, exact any) bool {
	if p.expr.Normal() {
		return p.matchesSelection(exact)
	}
	var values []any
	for _, path := range p.expr.Locate(doc, 0) {
		if v, ok := path.FirstFound(exact); ok {
			values = append(values, v)
		}
	}
	return p.matchesSelectedValue(values)
}

func (p *jsonPathPattern) matchesSelectedValue(selection any) bool {
	if selection == nil {
		return p.value.text.accepts(nil)
	}
	if pattern := p.value.jsonBody; pattern != nil {
		encoded, ok := pathValueString(selection)
		if !ok {
			return false
		}
		value, err := parseJSONBody([]byte(encoded), false)
		return err == nil && pattern.matchesValue(pattern.expected, value)
	}
	items, list := selection.([]any)
	if !list {
		items = []any{selection}
	}
	haveValue := false
	for _, item := range items {
		if value, ok := pathValueString(item); ok {
			haveValue = true
			if p.value.text.accepts([]string{value}) {
				return true
			}
		}
	}
	return !haveValue && p.value.text.accepts(nil)
}

func pathValueString(value any) (string, bool) {
	if value == nil {
		return "", false
	}
	if s, ok := value.(string); ok {
		return s, true
	}
	data, err := json.Marshal(value)
	return string(data), err == nil
}
