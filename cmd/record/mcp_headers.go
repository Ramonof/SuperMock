package main

import (
	"errors"
	"net/http"

	"golang.org/x/net/http/httpguts"
)

// Accept the header arrays returned by make_http_request as well as older
// clients' scalar fields. Reject ambiguous names before applying credentials.
type mcpHeaders map[string]any

func (fields mcpHeaders) parse() (http.Header, error) {
	out := make(http.Header, len(fields))
	for name, raw := range fields {
		key := http.CanonicalHeaderKey(name)
		if !httpguts.ValidHeaderFieldName(name) || out[key] != nil {
			return nil, errors.New("invalid or duplicate HTTP header name")
		}
		values, ok := raw.([]any)
		if !ok {
			values = []any{raw}
		}
		if len(values) == 0 {
			return nil, errors.New("expected at least one header value")
		}
		for _, v := range values {
			text, ok := v.(string)
			if !ok || !httpguts.ValidHeaderFieldValue(text) {
				return nil, errors.New("expected a string or nonempty array of valid HTTP header values")
			}
			out.Add(key, text)
		}
	}
	return out, nil
}
