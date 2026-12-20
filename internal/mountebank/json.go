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

// PredicateText keeps native matchers and nested predicates consistent.
// Mountebank equals compares JavaScript string representations. Numbers
// consequently use decimal notation for 1e-6 <= abs(n) < 1e21.
func PredicateText(op string, raw json.RawMessage) (string, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	switch value := v.(type) {
	case string:
		return value, nil
	case float64, bool:
		if op == "equals" {
			return scalarText(value), nil
		}
	}
	return "", errors.New("expected a string predicate or a numeric or boolean equals value")
}

func scalarText(value any) string {
	if number, ok := value.(float64); ok && number == 0 {
		return "0"
	}
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	data, _ := json.Marshal(value)
	return string(data)
}
