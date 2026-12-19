package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestRecordingCapturesOnlySelectedJSONPathValue(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(r.Header.Get("X-Reply"))) }))
	defer upstream.Close()
	manifest := writeManifest(t, "services: {orders: {}}\n")
	config := writeManifest(t, `import:
  stubTemplateTransformationRules:
    - filter:
        request:
          headers:
            Security-Context: {matchesJsonPath: "$.userId"}
      template:
        request:
          urlPath: /orders
          headers:
            Security-Context:
              matchesJsonPath:
                expression: "$.userId"
                equalTo: "{{ recordedValue }}"
            X-Team: {equalTo: "{{recordedValue}}"}
          queryParameters:
            market: {equalTo: "{{ recordedValue }}"}
          cookies:
            theme: {equalTo: "{{ recordedValue }}"}
`)
	opts, err := parseOptions([]string{upstream.URL, "--to=local:orders", "--config", manifest, "--import-config-file", config}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	proxy, _, err := opts.handler(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	request := func(prefix, user, extra, team, market, cookie string) *http.Request {
		r := httptest.NewRequest("GET", prefix+"/orders?market="+url.QueryEscape(market), nil)
		header, _ := json.Marshal(map[string]string{"userId": user, "extra": extra})
		r.Header.Set("Security-Context", string(header))
		r.Header.Set("X-Team", team)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "theme", Value: cookie})
		}
		return r
	}
	const quoted = `a"\{{danger}}`
	for _, user := range []string{"usr_123", quoted} {
		r := request("", user, "unrelated-private-field", "alpha", "a+b", "blue")
		r.Header.Set("X-Reply", user)
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, r)
		if w.Header().Get("X-SuperMock-Recording") != "created" {
			t.Fatal(w.Code, w.Body.String(), w.Header())
		}
	}
	w := httptest.NewRecorder()
	proxy.ServeHTTP(w, request("", "no-cookie", "other", "alpha", "a+b", ""))
	if w.Header().Get("X-SuperMock-Recording") != "discarded" {
		t.Fatal(w.Header())
	}
	data, err := readMappingBundle(opts.directory, false)
	if err != nil || bytes.Contains(data, []byte("unrelated-private-field")) || bytes.Contains(data, []byte("recordedValue")) {
		t.Fatal("unexpected captured fields", err)
	}
	array := request("", "unused", "other", "alpha", "a+b", "blue")
	array.Header.Set("Security-Context", `{"userId":[""]}`)
	w = httptest.NewRecorder()
	proxy.ServeHTTP(w, array)
	if w.Header().Get("X-SuperMock-Recording") != "discarded" {
		t.Fatal("expected a scalar", w.Header())
	}
	expectBundleSize(t, opts.directory, 2)
	service, _ := importRecordedBundle(t, opts.directory)
	for _, tc := range []struct {
		user, team, market, cookie string
		status                     int
	}{
		{"usr_123", "alpha", "a+b", "blue", 200}, {quoted, "alpha", "a+b", "blue", 200},
		{"usr_123", "beta", "a+b", "blue", 404}, {"usr_123", "alpha", "a b", "blue", 404},
		{"usr_123", "alpha", "a+b", "green", 404}, {"other", "alpha", "a+b", "blue", 404},
	} {
		w := httptest.NewRecorder()
		service.ServeStub(w, request("/projects/7", tc.user, "changed", tc.team, tc.market, tc.cookie))
		if w.Code != tc.status || w.Code == 200 && strings.TrimSpace(w.Body.String()) != tc.user {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
}
