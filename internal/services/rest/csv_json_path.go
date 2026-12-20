package rest

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/ohler55/ojg/jp"
)

// A row predicate binds one scalar. Collections and multi-result paths
// must never expand into a list of SQL operands.
func csvJSONPath(args string) (*templatePart, error) {
	tail, ok := cutTemplateWord(args, "request.body")
	if !ok || len(tail) < 2 || tail[0] != '"' && tail[0] != '\'' {
		return nil, errors.New("data filter requires jsonPath request.body and a quoted path")
	}
	expr, rest, err := readQuotedArgument(tail)
	if err != nil || strings.TrimSpace(rest) != "" || !strings.HasPrefix(expr, "$") {
		return nil, errors.New("expected a single JSONPath starting with $")
	}
	path, err := jp.ParseString(expr)
	if err != nil || !path.Normal() {
		return nil, errors.New("data filter requires a single JSON field or index")
	}
	return &templatePart{field: "dataJSONPath", path: path}, nil
}

func (term *csvArithmetic) needsJSONBody() bool {
	if term == nil {
		return false
	}
	for _, arg := range term.args {
		if arg.needsJSONBody() {
			return true
		}
	}
	return term.ref != nil && term.ref.field == "dataJSONPath" ||
		term.left.needsJSONBody() || term.right.needsJSONBody()
}

func (p *csvPredicate) needsJSONBody() bool {
	if p == nil {
		return false
	}
	if p.ref != nil && p.ref.field == "dataJSONPath" || p.arithmetic.needsJSONBody() || p.rhs.needsJSONBody() {
		return true
	}
	for i := range p.list {
		if p.list[i].needsJSONBody() {
			return true
		}
	}
	return p.left.needsJSONBody() || p.right.needsJSONBody()
}

func (m requestMetadata) dataJSONValue(part templatePart) (string, bool) {
	if m.dataJSON == nil || m.dataJSON.value == nil {
		return "", false
	}
	value, ok := part.path.FirstFound(m.dataJSON.value)
	if !ok {
		return "", false
	}
	switch item := value.(type) {
	case string:
		return item, !strings.ContainsRune(item, 0)
	case bool, json.Number:
		text, err := jsonTemplateText(item)
		return text, err == nil
	default:
		return "", false
	}
}
