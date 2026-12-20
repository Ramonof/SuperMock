package rest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Exercise the compiled mappings through the same HTTP handler that Runner uses.
type builtinClient struct {
	t   *testing.T
	api http.Handler
}

func newBuiltinClient(t *testing.T, slug string) builtinClient {
	t.Helper()
	item, err := lookupAPITemplate(context.Background(), nil, "builtin."+slug)
	if err != nil {
		t.Fatal(err)
	}
	return builtinClient{t, libraryPlayback(t, item)}
}

func (c builtinClient) send(method, path, body string, headers map[string]string, status int) *httptest.ResponseRecorder {
	c.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	c.api.ServeHTTP(w, req)
	if w.Code != status {
		c.t.Fatalf("%s %s: expected %d, got %d %.340s", method, path, status, w.Code, w.Body.String())
	}
	return w
}

func (c builtinClient) object(method, path, body string, status int) map[string]any {
	c.t.Helper()
	w := c.send(method, path, body, nil, status)
	var obj map[string]any
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") || json.Unmarshal(w.Body.Bytes(), &obj) != nil || obj == nil {
		c.t.Fatalf("%s %s: expected JSON object, got %.340s", method, path, w.Body.String())
	}
	return obj
}

func (c builtinClient) events(path, body string) ([]map[string]any, bool) {
	c.t.Helper()
	w := c.send("POST", path, body, nil, 200)
	raw := strings.ReplaceAll(w.Body.String(), "\r\n", "\n")
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") || !strings.HasSuffix(raw, "\n\n") {
		c.t.Fatalf("invalid stream %s: %.320s", path, raw)
	}
	var events []map[string]any
	for _, event := range strings.Split(strings.TrimSuffix(raw, "\n\n"), "\n\n") {
		name, data := "", event
		if strings.HasPrefix(event, "event: ") {
			var ok bool
			name, data, ok = strings.Cut(event[7:], "\n")
			if !ok {
				c.t.Fatal(event)
			}
		}
		value, ok := strings.CutPrefix(data, "data: ")
		if !ok {
			c.t.Fatal(data)
		}
		if value == "[DONE]" {
			if !strings.HasSuffix(raw, event+"\n\n") {
				c.t.Fatal("early DONE")
			}
			return events, true
		}
		var obj map[string]any
		if json.Unmarshal([]byte(value), &obj) != nil || obj == nil || name != "" && obj["type"] != name {
			c.t.Fatalf("invalid SSE event %.320s", event)
		}
		events = append(events, obj)
	}
	return events, false
}
