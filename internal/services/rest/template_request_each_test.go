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
	r.request = newRequestMetadata(req, strings.Repeat("/part", 4097))
	if _, err := r.render("{{size request.pathSegments}}", 100); err == nil {
		t.Fatal("unbounded path segment collection")
	}
}

func TestRequestPathSegments(t *testing.T) {
	req := httptest.NewRequest("GET", "/users//a%2Fb/%2B/+/u%20x/?ignored=yes", nil)
	r := templateRenderer{request: newRequestMetadata(req, req.URL.Path)}
	for source, want := range map[string]string{
		`{{request.pathSegments}}`: "/users//a/b/+/+/u x/",
		`{{request.pathSegments.0}}|{{request.pathSegments.[1]}}|{{originalRequest.pathSegments.2}}|{{request.pathSegments.9}}`: "users|a|b|",
		`{{size request.pathSegments}}`:                                    "6",
		`{{join originalRequest.pathSegments ':'}}`:                        "users:a:b:+:+:u x",
		`{{#each request.pathSegments as |seg i|}}{{i}}={{seg}};{{/each}}`: "0=users;1=a;2=b;3=+;4=+;5=u x;",
		`{{request.path.1}}/{{request.path.[2]}}`:                          "a/b",
	} {
		got, err := r.render(source, 256)
		if err != nil || got != want {
			t.Errorf("%s=%q, %v, want %q", source, got, err, want)
		}
	}
	got, err := RenderMessageTemplate(`{"segments":{{request.pathSegments}},"raw":"{{request.pathSegments}}"}`, req, nil)
	if err != nil || string(got) != `{"segments":["users","a","b","+","+","u x"],"raw":"/users//a/b/+/+/u x/"}` {
		t.Fatal(string(got), err)
	}
	root := httptest.NewRequest("GET", "/", nil)
	got, err = RenderMessageTemplate(`[{{request.pathSegments}},{{size request.pathSegments}},{{#if request.pathSegments}}true{{else}}false{{/if}}]`, root, nil)
	if err != nil || string(got) != `[[],0,false]` {
		t.Fatal(string(got), err)
	}
}

func TestRequestPathSegmentsImportedAndRecorded(t *testing.T) {
	var m wireMapping
	if err := json.Unmarshal([]byte(`{"request":{"method":"GET","urlPath":"/users/42/"},"response":{"transformers":["response-template"],"body":"{{request.pathSegments.[1]}}/{{size request.pathSegments}}"}}`), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, httptest.NewRequest("GET", "/projects/1/users/42/", nil))
	if w.Code != 200 || w.Body.String() != "42/2" {
		t.Fatal(w.Code, w.Body)
	}
	field, err := csvReference("request.pathSegments.1")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := journalMetadata(models.RestRequestLog{Path: "/users//42/"}, nil).lookup(*field); !ok || got != "42" {
		t.Fatal(got, ok)
	}
}
