package rest

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/ohler55/ojg/jp"
)

// An inline edit accepts JSON text or an already parsed value. A block
// supplies JSON text with the usual escaping rules for substitutions.
func (r *templateRenderer) jsonEditInput(call *templateHelperCall, scope []loopItem) (any, error) {
	var value any
	var err error
	if len(call.args) == 2 {
		part := call.args[1]
		if part.collection {
			value, _ = r.request.lookup(part)
		} else {
			value, err = r.operandValue(part, scope)
		}
		if value == nil && err == nil && part.field != "constant" {
			return nil, errors.New("missing JSON edit input")
		}
	} else {
		value, err = r.renderJSONBlock(call.body, scope)
	}
	if err != nil {
		return nil, err
	}
	input, ok := value.(string)
	if !ok {
		return value, nil
	}
	return r.parseJSONEditText(input)
}

func (r *templateRenderer) parseJSONEditText(input string) (any, error) {
	if err := r.checkJSONInput(input); err != nil {
		return nil, err
	}
	var doc templateJSONDocument
	if err := doc.parse(input); err != nil {
		return nil, err
	}
	if doc.value == nil && strings.Trim(input, " \r\n\t") != "null" {
		return nil, errors.New("invalid JSON edit input")
	}
	return doc.value, nil
}

func (r *templateRenderer) addJSONItem(call *templateHelperCall, scope []loopItem, limit int) (string, error) {
	doc, err := r.pathDocument(templatePart{pathSource: &call.args[0]}, scope)
	if err != nil {
		return "", err
	}
	var path jp.Expr
	if part, ok := call.options["jsonPath"]; ok {
		s, err := r.stringArgument(part, scope)
		if err != nil {
			return "", err
		}
		if len(s) == 0 || len(s) > 4096 || s[0] != '$' {
			return "", errors.New("expected a rooted jsonArrayAdd path")
		}
		path, err = jp.ParseString(s)
		if err != nil || !path.Normal() || len(path) > 128 {
			return "", errors.New("jsonArrayAdd path must select one array")
		}
		path = path[1:]
	}
	item, err := r.jsonEditInput(call, scope)
	if err != nil {
		return "", err
	}
	flatten, err := r.booleanOption(call, "flatten", scope, false)
	if err != nil {
		return "", err
	}
	maxItems := math.MaxInt
	if part, ok := call.options["maxItems"]; ok {
		v, err := r.operandValue(part, scope)
		if err != nil {
			return "", err
		}
		n, ok := v.(json.Number)
		count, err := strconv.ParseInt(string(n), 10, 32)
		if !ok || err != nil || count < 0 {
			return "", errors.New("maxItems must be a nonnegative integer")
		}
		maxItems = int(count)
	}
	added := []any{item}
	if items, ok := item.([]any); ok && flatten {
		added = items
	}
	result, err := editJSONPath(doc.value, path, func(target any) (any, error) {
		items, ok := target.([]any)
		if !ok {
			return nil, errors.New("jsonArrayAdd requires an array at the selected path")
		}
		addCount := min(maxItems, len(added))
		keepCount := min(maxItems-addCount, len(items))
		size := addCount + keepCount
		if size > 65536-r.steps {
			return nil, errors.New("jsonArrayAdd exceeds processing limit")
		}
		r.steps += size
		out := make([]any, 0, size)
		out = append(out, items[len(items)-keepCount:]...)
		return append(out, added[len(added)-addCount:]...), nil
	})
	if err != nil {
		return "", err
	}
	return writeTemplateJSON(result, false, limit)
}
