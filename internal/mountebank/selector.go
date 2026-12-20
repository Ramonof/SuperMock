package mountebank

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/ohler55/ojg/jp"
)

// A valid document with no matching nodes is different from malformed input.
type selector func(in *input, field, raw string) ([]any, bool)

func (o options) jsonSelector(raw json.RawMessage) (selector, error) {
	var config map[string]json.RawMessage
	var path string
	if json.Unmarshal(raw, &config) != nil || len(config) != 1 || json.Unmarshal(config["selector"], &path) != nil || !strings.HasPrefix(path, "$") {
		return nil, errors.New("jsonpath requires a selector starting with $")
	}
	if !o.sensitive {
		path = strings.ToLower(path)
	}
	expr, err := jp.ParseString(path)
	if err != nil {
		return nil, err
	}
	return func(in *input, field, raw string) (values []any, valid bool) {
		doc, ok := in.document(field, raw)
		if !ok {
			return nil, false
		}
		if !o.sensitive || o.except != nil {
			doc, ok = o.selectorDocument(doc, 0)
			if !ok {
				return nil, false
			}
		}
		return expr.Get(doc), true
	}, nil
}

// Never change the document shared with case-sensitive predicates, and
// preserve the original order for indexed selectors.
func (o options) selectorDocument(value any, depth int) (any, bool) {
	if depth > 64 {
		return nil, false
	}
	switch v := value.(type) {
	case map[string]any:
		obj := make(map[string]any, len(v))
		for k, item := range v {
			key := k
			if !o.sensitive {
				key = strings.ToLower(k)
			}
			if _, exists := obj[key]; exists {
				return nil, false
			}
			child, ok := o.selectorDocument(item, depth+1)
			if !ok {
				return nil, false
			}
			obj[key] = child
		}
		return obj, true
	case []any:
		items := make([]any, len(v))
		for i, item := range v {
			child, ok := o.selectorDocument(item, depth+1)
			if !ok {
				return nil, false
			}
			items[i] = child
		}
		return items, true
	case string:
		v = o.strip(v)
		if !o.sensitive {
			v = strings.ToLower(v)
		}
		return v, true
	default:
		return value, true
	}
}

func selectedValue(values []any) any {
	if len(values) == 1 {
		return values[0]
	}
	return values
}

func (c *compiler) selectedCheck(op, field, name string, want json.RawMessage, opts options) (check, error) {
	test, err := c.jsonPredicate(op, want, opts, 0)
	if err != nil {
		return nil, err
	}
	return func(in *input) bool {
		var selected []any
		rawValues := in.values(field, name, opts.sensitive)
		valid := len(rawValues) == 0
		for _, raw := range rawValues {
			values, ok := opts.selectValues(in, field, raw)
			if ok {
				valid = true
				selected = append(selected, values...)
			}
		}
		if !valid {
			return false
		}
		if op == "exists" && (string(want) == "true" || string(want) == "false") {
			return (len(selected) > 0) == (string(want) == "true")
		}
		return len(selected) > 0 && test(selectedValue(selected))
	}, nil
}

// For deepEquals retain all named fields, even those outside the expected
// set. Collapsing to just the requested names would accept extra parameters.
func (s selector) deepSelection(in *input, field string, value any) (any, bool) {
	switch v := value.(type) {
	case string:
		values, ok := s(in, field, v)
		return selectedValue(values), ok
	case map[string]any:
		for key, item := range v {
			result, ok := s.deepSelection(in, field, item)
			if !ok {
				return nil, false
			}
			v[key] = result
		}
	case []any:
		for i, item := range v {
			result, ok := s.deepSelection(in, field, item)
			if !ok {
				return nil, false
			}
			v[i] = result
		}
	}
	return value, true
}
