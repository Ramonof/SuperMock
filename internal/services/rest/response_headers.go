package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"golang.org/x/net/http/httpguts"
)

// The stored response_headers object and WireMock mappings share a format.
// Keep repeated fields separate: a Set-Cookie value may itself contain commas.
type responseHeaders map[string][]string

func (h *responseHeaders) UnmarshalJSON(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return errors.New("response headers must be an object")
	}
	out := responseHeaders{}
	seen := map[string]bool{}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || !httpguts.ValidHeaderFieldName(name) {
			return errors.New("invalid response header name")
		}
		canonical := http.CanonicalHeaderKey(name)
		if seen[canonical] {
			return fmt.Errorf("duplicate header %q: use an array for multiple values", name)
		}
		seen[canonical] = true
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return err
		}
		var values []*string
		if raw[0] == '[' {
			if json.Unmarshal(raw, &values) != nil || len(values) == 0 {
				return fmt.Errorf("header %q requires a nonempty string array", name)
			}
		} else {
			var value *string
			if json.Unmarshal(raw, &value) != nil {
				return fmt.Errorf("header %q requires a string or string array", name)
			}
			values = []*string{value}
		}
		if len(values) > 1 {
			switch canonical {
			case "Content-Length", "Content-Type", "Transfer-Encoding":
				return fmt.Errorf("header %q requires one value", name)
			}
		}
		for _, value := range values {
			if value == nil || !httpguts.ValidHeaderFieldValue(*value) {
				return fmt.Errorf("invalid response header value for %q", name)
			}
			out[name] = append(out[name], *value)
		}
	}
	if _, err := d.Token(); err != nil {
		return err
	}
	*h = out
	return nil
}

func (h responseHeaders) MarshalJSON() ([]byte, error) {
	obj := make(map[string]any, len(h))
	for k, values := range h {
		if len(values) == 1 {
			obj[k] = values[0]
		} else {
			obj[k] = values
		}
	}
	return json.Marshal(obj)
}

func (h responseHeaders) first(name string) string {
	for key, values := range h {
		if strings.EqualFold(key, name) && len(values) > 0 {
			return values[0]
		}
	}
	return ""
}

func (h responseHeaders) openAPI() map[string]any {
	result := make(map[string]any, len(h))
	for name, values := range h {
		if len(values) == 1 {
			result[name] = map[string]any{"schema": map[string]string{"type": "string"}, "example": values[0]}
		} else {
			result[name] = map[string]any{"schema": map[string]any{"type": "array", "items": map[string]string{"type": "string"}}, "example": values}
		}
	}
	return result
}
