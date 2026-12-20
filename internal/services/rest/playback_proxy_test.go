package rest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/runnerproxy"
)

func TestPlaybackProxyRequiresPermissionAndValidOptions(t *testing.T) {
	var origins runnerproxy.Origins
	if err := origins.Add("http://localhost:8080"); err != nil {
		t.Fatal(err)
	}
	bundle := func(response string) []byte {
		return []byte(`{"mappings":[{"request":{"urlPath":"/stock"},"response":{` + response + `}}]}`)
	}
	const base = `"proxyBaseUrl":"http://localhost:8080"`
	if _, err := NewPlayback(bundle(base)); err == nil {
		t.Fatal("default playback enabled forwarding")
	}
	// The server can understand the same mapping without acquiring the
	// Runner process's permission to forward it.
	var server wireBundle
	if err := json.Unmarshal(bundle(base), &server); err != nil {
		t.Fatal(err)
	}
	stub, err := server.Mappings[0].stub(1)
	if err != nil || stub.Type != "proxy" {
		t.Fatal(err, stub)
	}
	if _, err := new(Rest).resolveProxy(1, stub); err == nil {
		t.Fatal("inherited Runner grant")
	}
	for _, invalid := range []string{
		`"proxyBaseUrl":"http://localhost:8081"`,
		`"proxyBaseUrl":"http://{{request.query.host}}"`,
		`"proxyBaseUrl":"http://localhost:8080/{{bad","transformers":["response-template"]`,
		`"removeProxyRequestHeaders":["X-Private"]`,
		base + `,"body":""`, base + `,"fault":"EMPTY_RESPONSE"`,
		base + `,"additionalProxyRequestHeaders":{"X-a":"1","x-A":"2"}`,
		base + `,"additionalProxyRequestHeaders":{"X-Test":"bad\r\nValue"}`,
		base + `,"removeProxyRequestHeaders":["bad name"]`,
		base + `,"headers":{"Content-Length":"55"}`,
		base + `,"proxyUrlPrefixToRemove":"relative"`,
		base + `,"unsupported":true`,
	} {
		if _, err := NewPlaybackWithProxy(bundle(invalid), nil, nil, origins); err == nil {
			t.Errorf("accepted %s", invalid)
		}
	}
}

func TestPlaybackProxyPreservesMatchedBodyScenarioAndCSV(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != "box" || r.URL.Path != "/sku/stock/box" || r.Header.Get("X-Row") != "12" || r.Header.Get("X-Body") != "box" || r.Header.Get("Cookie") != "" {
			t.Errorf("received %s %v %q, %v", r.URL, r.Header, data, err)
		}
		w.WriteHeader(202)
		io.WriteString(w, "accepted")
	}))
	defer up.Close()
	var origins runnerproxy.Origins
	if err := origins.Add(up.URL); err != nil {
		t.Fatal(err)
	}
	sources := PlaybackSources{"stock": func() (models.CSVTable, bool) {
		return models.CSVTable{Columns: []string{"sku", "qty"}, Rows: [][]string{{"box", "12"}}}, true
	}}
	raw := fmt.Sprintf(`{"mappings":[
		{"scenarioName":"cart","requiredScenarioState":"Started","newScenarioState":"Saved",
		"request":{"urlPathTemplate":"/stock/{code}","method":"POST","bodyPatterns":[{"equalTo":"box"}],
		"customMatcher":{"name":"data-exists","parameters":{"id":"stock","query":"sku = '{{request.path.code}}'"}}},
		"response":{"proxyBaseUrl":"%s/sku","additionalProxyRequestHeaders":{"X-Row":"{{data.items.0.qty}}","X-Body":"{{request.body}}"},"removeProxyRequestHeaders":["cookie"],"transformers":["response-template"]}},
		{"scenarioName":"cart","requiredScenarioState":"Saved","request":{"method":"POST","urlPath":"/stock/box"},"response":{"status":201,"body":"already saved"}}
	]}`, up.URL)
	h, err := NewPlaybackWithProxy([]byte(raw), sources, nil, origins)
	if err != nil {
		t.Fatal(err)
	}
	clear(origins)
	for _, tc := range []struct {
		path, body string
		status     int
	}{{"other", "box", 404}, {"box", "wrong", 404}, {"box", "box", 202}, {"box", "box", 201}} {
		req := httptest.NewRequest("POST", "/stock/"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Cookie", "session=local")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}
