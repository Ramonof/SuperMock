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

func TestRecordingBodyValuesReplay(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(201) }))
	defer up.Close()
	manifest := writeManifest(t, "services: {orders: {}}\n")
	config := writeManifest(t, `import:
  stubTemplateTransformationRules:
    - template:
        request:
          bodyPatterns:
            - matchesJsonPath: {expression: "$.account.id", equalTo: "{{recordedValue}}"}
            - matchesJsonPath: {expression: "$.enabled", equalTo: "{{ recordedValue }}"}
    - filter: {request: {urlPath: /literal}}
      template:
        request:
          bodyPatterns: [{equalTo: "{{recordedValue}}", caseInsensitive: true}]
`)
	opts, err := parseOptions([]string{up.URL, "--to=local:orders", "--config", manifest, "--import-config-file", config}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	proxy, _, err := opts.handler(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, body, out string }{
		{"/orders", `{"account":{"id":"A\"1"},"enabled":true,"private":"unrelated-field"}`, "created"},
		{"/orders", `{"account":{"id":"B"},"enabled":false}`, "created"},
		{"/orders", `{"account":{},"enabled":true}`, "discarded"},
		{"/orders", `{"account":{"id":"A\"1"},"enabled":[true]}`, "discarded"},
		{"/literal", `Mixed {{recordedValue}}`, "created"},
	} {
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
		if w.Code != 201 || w.Header().Get("X-SuperMock-Recording") != tc.out {
			t.Fatal(tc, w.Code, w.Header())
		}
	}
	data, err := readMappingBundle(opts.directory, false)
	if err != nil || bytes.Contains(data, []byte("unrelated-field")) {
		t.Fatal(string(data), err)
	}
	service, _ := importRecordedBundle(t, opts.directory)
	for _, tc := range []struct {
		path, body string
		want       int
	}{
		{"/orders", `{"enabled":true,"account":{"id":"A\"1"}}`, 201},
		{"/orders", `{"enabled":false,"account":{"id":"A\"1"}}`, 404},
		{"/orders", `{"enabled":false,"account":{"id":"B"}}`, 201},
		{"/literal", `mixed {{recordedValue}}`, 201},
		{"/literal", "other", 404},
	} {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("POST", "/projects/7"+tc.path, strings.NewReader(tc.body)))
		if w.Code != tc.want {
			t.Error(tc, w.Code, w.Body.String())
		}
	}
}

func TestRecordingFormValuesReplay(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(202) }))
	defer up.Close()
	manifest := writeManifest(t, "services: {orders: {}}\n")
	config := writeManifest(t, `import:
  stubTemplateTransformationRules:
    - template:
        request:
          urlPath: /form
          bodyPatterns: []
          formParameters:
            team: {equalTo: "{{recordedValue}}"}
            profile:
              matchesJsonPath: {expression: "$.id", equalTo: "{{recordedValue}}"}
`)
	opts, err := parseOptions([]string{up.URL, "--to=local:orders", "--config", manifest, "--import-config-file", config}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	proxy, _, err := opts.handler(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	makeReq := func(prefix, content, body string) *http.Request {
		req := httptest.NewRequest("POST", prefix+"/form?team=query", strings.NewReader(body))
		req.Header.Set("Content-Type", content)
		return req
	}
	const media = "application/x-www-form-urlencoded; charset=utf-8"
	profile := "profile=" + url.QueryEscape(`{"id":"42","unused":"sensitive"}`)
	for _, tc := range []struct{ content, body, out string }{
		{media, profile + "&team=a%2Bb&team=another&secret=private", "created"},
		{"text/plain", profile + "&team=x", "discarded"},
		{media, profile, "discarded"},
		{media, profile + "&team=%ff", "discarded"},
		{media, profile + "&team=%ZZ", "discarded"},
		{media, profile + "&team=", "created"},
	} {
		out := httptest.NewRecorder()
		proxy.ServeHTTP(out, makeReq("", tc.content, tc.body))
		if out.Code != 202 || out.Header().Get("X-SuperMock-Recording") != tc.out {
			t.Fatal(tc, out.Code, out.Header())
		}
	}
	data, err := readMappingBundle(opts.directory, false)
	if err != nil || bytes.Contains(data, []byte("sensitive")) || bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("another")) {
		t.Fatal(string(data), err)
	}
	service, _ := importRecordedBundle(t, opts.directory)
	for _, tc := range []struct {
		body string
		want int
	}{
		{`team=a%2Bb&profile={"id":"42"}`, 202},
		{`team=a+b&profile={"id":"42"}`, 404},
		{`team=a%2Bb&profile={"id":"43"}`, 404},
		{`team=&profile={"id":"42"}`, 202},
		{`profile={"id":"42"}`, 404},
	} {
		w := httptest.NewRecorder()
		service.ServeStub(w, makeReq("/projects/7", media, tc.body))
		if w.Code != tc.want {
			t.Error(tc, w.Code, w.Body.String())
		}
	}
}

func TestRecordingPathValuesReplay(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(202) }))
	defer up.Close()
	manifest := writeManifest(t, "services: {orders: {}}\n")
	config := writeManifest(t, `import:
  stubTemplateTransformationRules:
    - template:
        request:
          urlPathTemplate: "/files/{name}.{ext}"
          pathParameters:
            name: {equalTo: "{{ recordedValue }}"}
            ext: {equalTo: "txt"}
`)
	opts, err := parseOptions([]string{up.URL, "--to=local:orders", "--config", manifest, "--import-config-file", config}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	proxy, _, err := opts.handler(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, out string }{
		{"/files/x%2Fy.txt?private=skip-me", "created"},
		{"/files/z+a.txt", "created"},
		{"/files/z+a.json", "discarded"},
		{"/files/x/y.txt", "discarded"},
	} {
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != 202 || w.Header().Get("X-SuperMock-Recording") != tc.out {
			t.Fatal(tc, w.Code, w.Header())
		}
	}
	data, err := readMappingBundle(opts.directory, false)
	if err != nil || bytes.Contains(data, []byte("skip-me")) || bytes.Contains(data, []byte("recordedValue")) {
		t.Fatal(string(data), err)
	}
	service, _ := importRecordedBundle(t, opts.directory)
	for path, want := range map[string]int{"/files/x%2fy.txt?other=1": 202, "/files/x/y.txt": 404, "/files/z+a.txt": 202, "/files/z%20a.txt": 404, "/files/z+a.json": 404} {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/7"+path, nil))
		if w.Code != want {
			t.Error(path, w.Code, w.Body.String())
		}
	}
}

func TestRecordingXPathReplay(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(201) }))
	defer up.Close()
	manifest := writeManifest(t, "services: {orders: {}}\n")
	config := writeManifest(t, `import:
  stubTemplateTransformationRules:
    - template:
        request:
          bodyPatterns:
            - matchesXPath: {expression: "/p:order/p:id/text()", equalTo: "{{recordedValue}}"}
              xPathNamespaces: {p: "urn:orders"}
          headers:
            X-Context:
              matchesXPath: {expression: "/team/@name", equalTo: "{{recordedValue}}", caseInsensitive: true}
`)
	opts, err := parseOptions([]string{up.URL, "--to=local:orders", "--config", manifest, "--import-config-file", config}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	proxy, _, err := opts.handler(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	makeReq := func(prefix, team, body string) *http.Request {
		r := httptest.NewRequest("POST", prefix+"/orders", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/xml")
		r.Header.Set("X-Context", "<team name='"+team+"'/>")
		return r
	}
	for _, tc := range []struct{ body, out string }{
		{`<order xmlns="urn:orders"><id>A&amp;B</id><note>private</note></order>`, "created"},
		{`<order xmlns="urn:orders"><id>A</id><id>B</id></order>`, "discarded"},
		{`<order><id>wrong namespace</id></order>`, "discarded"},
	} {
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, makeReq("", "Alpha", tc.body))
		if w.Code != 201 || w.Header().Get("X-SuperMock-Recording") != tc.out {
			t.Fatal(tc, w.Code, w.Header())
		}
	}
	data, err := readMappingBundle(opts.directory, false)
	if err != nil || bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("recordedValue")) {
		t.Fatal(string(data), err)
	}
	service, _ := importRecordedBundle(t, opts.directory)
	for _, tc := range []struct {
		team, id string
		want     int
	}{{"alpha", "A&amp;B", 201}, {"beta", "A&amp;B", 404}, {"Alpha", "other", 404}} {
		w := httptest.NewRecorder()
		service.ServeStub(w, makeReq("/projects/7", tc.team, `<x:order xmlns:x="urn:orders"><x:id>`+tc.id+`</x:id></x:order>`))
		if w.Code != tc.want {
			t.Error(tc, w.Code, w.Body.String())
		}
	}
}
