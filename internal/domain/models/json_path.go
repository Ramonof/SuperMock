package models

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/ohler55/ojg/jp"
	"github.com/ohler55/ojg/oj"
)

type jsonPathPattern struct {
	source string
	expr   jp.Expr
}

func newJSONPathPattern(raw json.RawMessage) (*jsonPathPattern, error) {
	var source string
	if json.Unmarshal(raw, &source) != nil || !strings.HasPrefix(source, "$") {
		return nil, errors.New("matchesJsonPath requires an expression starting with $")
	}
	expr, err := jp.ParseString(source)
	if err != nil {
		return nil, err
	}
	return &jsonPathPattern{source: source, expr: expr}, nil
}

func parsePathDocument(body []byte) (any, error) {
	if !utf8.Valid(body) || !json.Valid(body) {
		return nil, errors.New("expected a single UTF-8 JSON value")
	}
	return oj.Parse(body)
}

func (p *jsonPathPattern) matches(doc any) bool {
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
