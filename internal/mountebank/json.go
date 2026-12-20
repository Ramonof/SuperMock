package mountebank

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// Distinguish a malformed document from an absent key in a valid one.
// Multiple conditions on a body share one immutable parsed document.
func (in *input) document(field, raw string) (any, bool) {
	if field != "body" {
		var doc any
		err := json.Unmarshal([]byte(raw), &doc)
		return doc, err == nil
	}
	if !in.jsonParsed {
		in.jsonParsed = true
		in.jsonValid = json.Unmarshal([]byte(raw), &in.jsonBody) == nil
	}
	return in.jsonBody, in.jsonValid
}

type valueCheck func(any) bool

// A single predicate can select any array item. Keep all comparisons
// for an object on that same item, including nested object predicates.
func anyItem(test valueCheck) valueCheck {
	return func(value any) bool {
		if items, ok := value.([]any); ok {
			return slices.ContainsFunc(items, test)
		}
		return test(value)
	}
}

func (c *compiler) jsonPredicate(op string, raw json.RawMessage, opts options, depth int) (valueCheck, error) {
	c.remaining--
	if depth > 16 || c.remaining < 0 {
		return nil, errors.New("JSON predicate too complex")
	}
	switch raw[0] {
	case '{':
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, err
		}
		checks := make(map[string]valueCheck, len(fields))
		for key, child := range fields {
			check, err := c.jsonPredicate(op, child, opts, depth+1)
			if err != nil {
				return nil, err
			}
			checks[key] = check
		}
		return anyItem(func(value any) bool {
			obj, ok := value.(map[string]any)
			if !ok {
				return false
			}
			for key, check := range checks {
				actual, found := obj[key]
				if !found && !opts.sensitive {
					for name, item := range obj {
						if strings.EqualFold(key, name) {
							actual = item
							break
						}
					}
				}
				if !check(actual) {
					return false
				}
			}
			return true
		}), nil
	case '[':
		var parts []json.RawMessage
		if err := json.Unmarshal(raw, &parts); err != nil {
			return nil, err
		}
		checks := make([]valueCheck, len(parts))
		for i, part := range parts {
			check, err := c.jsonPredicate(op, part, opts, depth+1)
			if err != nil {
				return nil, err
			}
			checks[i] = check
		}
		return func(value any) bool {
			items, ok := value.([]any)
			if !ok {
				return false
			}
			for _, check := range checks {
				if !slices.ContainsFunc(items, check) {
					return false
				}
			}
			return true
		}, nil
	}
	if op == "equals" && raw[0] != '"' {
		var value any
		if json.Unmarshal(raw, &value) != nil || value == nil {
			return nil, errors.New("expected a JSON scalar")
		}
		raw, _ = json.Marshal(scalarText(value))
	}
	test, err := opts.scalar(op, "body", raw)
	if err != nil {
		return nil, err
	}
	if op == "exists" {
		return func(value any) bool {
			switch value.(type) {
			case []any, map[string]any:
				return string(raw) == "true"
			default:
				return test(scalarText(value))
			}
		}, nil
	}
	return anyItem(func(value any) bool {
		switch value.(type) {
		case []any, map[string]any:
			return false
		default:
			return test(scalarText(value))
		}
	}), nil
}

func scalarText(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	data, _ := json.Marshal(value)
	return string(data)
}
