package mountebank

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/http/httpguts"
)

// The top-level fields are independent. Inside each field deepEquals
// compares the entire value, including extra keys and duplicate array items.
func (c *compiler) deepEquals(raw json.RawMessage, sensitive bool) (check, error) {
	var fields map[string]any
	if json.Unmarshal(raw, &fields) != nil || len(fields) == 0 {
		return nil, errors.New("expected deepEquals request fields")
	}
	var checks []check
	for field, want := range fields {
		switch field {
		case "query", "headers", "form":
			obj, ok := want.(map[string]any)
			if !ok {
				return nil, errors.New("deepEquals expects a field map")
			}
			for key := range obj {
				if key == "" || field == "headers" && !httpguts.ValidHeaderFieldName(key) {
					return nil, errors.New("invalid deepEquals field name")
				}
			}
		case "method", "path":
			if s, ok := want.(string); !ok || s == "" {
				return nil, errors.New("expected a nonempty method or path")
			}
		case "body":
		default:
			return nil, errors.New("unsupported deepEquals request field")
		}
		expected, ok := deepKey(want, sensitive, 0, &c.remaining)
		if !ok {
			return nil, errors.New("deepEquals predicate too complex")
		}
		checks = append(checks, func(in *input) bool {
			var actual any
			switch field {
			case "query":
				actual = fieldMap(in.query)
			case "headers":
				headers := in.request.Header.Clone()
				if headers == nil {
					headers = http.Header{}
				}
				if in.request.Host != "" {
					headers.Set("Host", in.request.Host)
				}
				if in.request.ContentLength > 0 && headers.Get("Content-Length") == "" {
					headers.Set("Content-Length", strconv.FormatInt(in.request.ContentLength, 10))
				}
				actual = fieldMap(headers)
			case "form":
				in.loadBody(true)
				if in.form == nil {
					return false
				}
				actual = fieldMap(in.form)
			case "body":
				in.loadBody(false)
				switch want.(type) {
				case map[string]any, []any:
					if json.Unmarshal([]byte(in.body), &actual) != nil {
						return false
					}
				default:
					actual = in.body
				}
			default:
				actual = in.values(field, "", sensitive)[0]
			}
			key, ok := deepKey(actual, sensitive, 0, nil)
			return ok && key == expected
		})
	}
	return combine(checks, false), nil
}

// HTTP parsers expose singleton values as strings and repeated values as arrays.
func fieldMap(fields map[string][]string) map[string]any {
	result := make(map[string]any, len(fields))
	for k, values := range fields {
		if len(values) == 1 {
			result[k] = values[0]
			continue
		}
		list := make([]any, len(values))
		for i, v := range values {
			list[i] = v
		}
		result[k] = list
	}
	return result
}

// Quote each leaf before joining. Keys and array items are sorted separately
// at every level, so object order and array order never affect equality.
func deepKey(value any, sensitive bool, depth int, budget *int) (string, bool) {
	if depth > 64 {
		return "", false
	}
	if budget != nil {
		*budget--
		if *budget < 0 {
			return "", false
		}
	}
	quote := func(s string) string {
		if !sensitive {
			s = strings.ToLower(s)
		}
		return strconv.Quote(s)
	}
	switch v := value.(type) {
	case map[string]any:
		parts := make([]string, 0, len(v))
		for k, item := range v {
			key, ok := deepKey(item, sensitive, depth+1, budget)
			if !ok {
				return "", false
			}
			parts = append(parts, quote(k)+":"+key)
		}
		slices.Sort(parts)
		return "{" + strings.Join(parts, ",") + "}", true
	case []any:
		parts := make([]string, len(v))
		for i, item := range v {
			key, ok := deepKey(item, sensitive, depth+1, budget)
			if !ok {
				return "", false
			}
			parts[i] = key
		}
		slices.Sort(parts)
		return "[" + strings.Join(parts, ",") + "]", true
	case string:
		return quote(v), true
	default:
		// Mountebank coerces numbers, booleans and null to their text form.
		raw, err := json.Marshal(v)
		return quote(string(raw)), err == nil
	}
}
