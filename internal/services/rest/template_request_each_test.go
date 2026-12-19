package rest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestEachRequestValuesWireMockRoundTrip(t *testing.T) {
	body := `{{#each request.query.[a.b] as |value index|}}{{index}}=[{{value}}];{{else}}none{{/each}}|{{#each request.headers.[x-tag]}}{{this}}{{#unless @last}};{{/unless}}{{/each}}|{{#each request.cookies.sid as |id|}}{{id}};{{/each}}`
	var mapping wireMapping
	data, err := json.Marshal(map[string]any{"request": map[string]any{"urlPath": "/tags", "method": "POST"}, "response": map[string]any{"transformers": []string{"response-template"}, "body": body, "headers": map[string]string{"X-Values": "{{#each request.query.[a.b]}}{{this}}{{#unless @last}},{{/unless}}{{else}}none{{/each}}"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &mapping); err != nil {
		t.Fatal(err)
	}
	stub, err := mapping.stub(7)
	if err != nil {
		t.Fatal(err)
	}
	exported, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = exported.stub(7)
	if err != nil {
		t.Fatal(err)
	}
	service := newTestService(&testStore{stubs: []models.RestStub{stub}})
	server := httptest.NewServer(http.HandlerFunc(service.ServeStub))
	defer server.Close()
	for _, tc := range []struct{ query, body, header string }{
		{"?a.b=one&a.b=&a.b=%26", "0=[one];1=[];2=[&amp;];|a,b;c|first;second;", "one,,&amp;"},
		{"?a.b=", "0=[];|a,b;c|first;second;", ""},
		{"", "none|a,b;c|first;second;", "none"},
	} {
		req, err := http.NewRequest("POST", server.URL+"/projects/7/tags"+tc.query, strings.NewReader(strings.Repeat("a", 1<<20+1)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Add("X-Tag", "a,b")
		req.Header.Add("X-Tag", "c")
		req.Header.Set("Cookie", "sid=first; sid=second")
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 || string(content) != tc.body || res.Header.Get("X-Values") != tc.header {
			t.Fatalf("query %q: got %d %q %v (%v)", tc.query, res.StatusCode, content, res.Header, err)
		}
	}
}

func TestEachRequestValuesBounds(t *testing.T) {
	for _, expr := range []string{"request.method", "request.query.tag.first", "request.path.[0]"} {
		if _, err := parseRequestTemplate("{{#each " + expr + "}}{{this}}{{/each}}"); err == nil {
			t.Fatal("accepted scalar", expr)
		}
	}
	stub := models.RestStub{Name: "many", Path: "/tags", Method: "GET", Type: "template", ResponseBody: "{{#each request.query.tag}}x{{/each}}"}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/projects/7/tags?"+strings.Repeat("tag=a&", 4096)+"tag=b", nil)
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 500 || strings.HasPrefix(w.Body.String(), "x") {
		t.Fatalf("got %d %.50q", w.Code, w.Body.String())
	}
}

func TestEachWholeRequestCollections(t *testing.T) {
	req := httptest.NewRequest("GET", "/users/ada?z=last&a.b=one&a.b=%26&a.b=", nil)
	req.Header.Add("X-Tag", "a,b")
	req.Header.Add("X-Tag", "c")
	req.Header.Set("Cookie", "sid=first; sid=second")
	r := templateRenderer{request: newRequestMetadata(req, "/users/ada")}
	for _, tc := range []struct{ expr, want string }{
		{`{{#each request.query as |values key|}}{{key}}={{values}}[{{#each values}}{{../@key}}:{{this}};{{/each}}]{{/each}}`, "a.b=one[a.b:one;a.b:&amp;;a.b:;]z=last[z:last;]"},
		{`{{#each originalRequest.cookies}}{{@key}}={{this.first}}/{{this.last}}/{{this.[-2]}}/{{this.2}}{{/each}}`, "sid=first/second/first/"},
		{`{{#each request.headers as |values name|}}{{name}}={{values}}:{{size values}};{{/each}}`, "Cookie=sid=first; sid=second:1;X-Tag=a,b:2;"},
		{`{{#each request.path as |part i|}}{{i}}={{part}};{{/each}}`, "0=users;1=ada;"},
		{`{{request.path}}`, "/users/ada"},
	} {
		got, err := r.render(tc.expr, 4096)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q, want %q, err=%v", tc.expr, got, tc.want, err)
		}
	}
	empty := templateRenderer{request: newRequestMetadata(httptest.NewRequest("GET", "/", nil), "/")}
	for _, key := range []string{"query", "cookies", "headers", "path"} {
		got, err := empty.render("{{#each request."+key+"}}bad{{else}}empty{{/each}}", 100)
		if err != nil || got != "empty" {
			t.Fatal(key, got, err)
		}
	}
}

func TestRequestCollectionIterationLimits(t *testing.T) {
	req := httptest.NewRequest("GET", "/?"+strings.Repeat("key=a&", 4097), nil)
	r := templateRenderer{request: newRequestMetadata(req, "/")}
	if _, err := r.render("{{#each request.query}}{{this}}{{/each}}", 100); err == nil {
		t.Fatal("unbounded grouped values")
	}
}
