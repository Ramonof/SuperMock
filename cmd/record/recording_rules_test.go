package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecordTransformationRules(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(201); w.Write([]byte("from upstream")) }))
	defer up.Close()
	config := writeManifest(t, `import:
  stubTemplateTransformationRules:
    - template:
        request:
          urlPath: /orders
          headers: {X-Plan: {equalTo: basic}}
    - filter:
        request:
          method: POST
          headers: {X-Plan: {equalTo: plus}}
          bodyPatterns: [{matchesJsonPath: "$.id"}]
      template:
        request:
          headers: {x-plan: {contains: plu}}
          queryParameters: {market: {equalTo: eu}}
          bodyPatterns: [{matchesJsonPath: "$.id"}]
`)
	manifest := writeManifest(t, "services: {orders: {target: '"+up.URL+"'}}\n")
	options, err := parseServices([]string{"many", "--config", manifest, "--local", "--import-config-file", config}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	handler, _, err := options[0].handler(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ plan, body, want string }{
		{"plus", `{"id":1}`, "created"}, {"other", `{"id":1}`, "discarded"}, {"plus", "{}", "discarded"},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/orders?market=eu&page=1", strings.NewReader(tc.body))
		r.Header.Set("X-Plan", tc.plan)
		handler.ServeHTTP(w, r)
		if w.Code != 201 || w.Body.String() != "from upstream" || w.Header().Get("X-SuperMock-Recording") != tc.want {
			t.Fatal(w.Code, w.Body.String(), w.Header())
		}
	}
	expectBundleSize(t, options[0].directory, 1)
	service, _ := importRecordedBundle(t, options[0].directory)
	for _, tc := range []struct {
		plan, query, body string
		want              int
	}{
		{"plus", "market=eu&page=2", `{"id":2}`, 201},
		{"plus", "market=us", `{"id":2}`, 404},
		{"basic", "market=eu", `{"id":2}`, 404},
		{"plus", "market=eu", "{}", 404},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/projects/7/orders?"+tc.query, strings.NewReader(tc.body))
		r.Header.Set("X-Plan", tc.plan)
		service.ServeStub(w, r)
		if w.Code != tc.want {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
}

func TestRejectUnsupportedRecordingTransformations(t *testing.T) {
	for _, rule := range []string{
		"{}", "{template: {response: {status: 500}}}", "{filter: {response: {}}, template: {request: {}}}",
		"{template: {request: {unknown: true}}}", "{template: {request: {urlPathPattern: '['}}}",
		"{template: {request: {headers: {X: {contains: '{{unknown}}'}}}}}",
	} {
		rules := writeManifest(t, "import:\n  stubTemplateTransformationRules:\n    - "+rule+"\n")
		if _, err := parseOptions([]string{"http://example.org", "--out", "tmp", "--import-config-file", rules}, io.Discard); err == nil {
			t.Errorf("accepted %s", rule)
		}
	}
}
