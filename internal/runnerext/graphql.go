package runnerext

import (
	"encoding/json"
	"net/http"
	"net/url"
)

// graphResponse returns a WireMock response definition or preserves the miss.
// The worker gate keeps the current schema and mappings together.
func (e *Engine) graphResponse(input []byte) string {
	var request struct {
		Method, URL string
		Body        []byte
	}
	if json.Unmarshal(input, &request) != nil {
		return "miss"
	}
	target, err := url.ParseRequestURI(request.URL)
	if err != nil {
		return "miss"
	}
	status, body := e.graphQL.Fallback(&http.Request{Method: request.Method, URL: target}, request.Body)
	if status == 0 {
		return "miss"
	}
	headers := map[string]string{"Content-Type": "application/json; charset=utf-8"}
	if status == http.StatusMethodNotAllowed {
		headers["Allow"] = "POST"
	}
	data, _ := json.Marshal(map[string]any{"status": status, "headers": headers, "base64Body": body})
	return string(data)
}
