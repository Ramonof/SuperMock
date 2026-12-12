package rest

import (
	"SuperStub/internal/domain/models"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServeRequestTemplate(t *testing.T) {
	stub := models.RestStub{ID: 2, Name: "render", Method: "POST", Path: "/items/{id}", Type: "template", ResponseStatus: 201, ResponseHeaders: `{"Content-Type":"text/custom"}`, ResponseBody: "{{request.method}} {{request.path}} {{request.url}} {{request.path.[1]}} {{request.query.a}} {{request.query.a.[1]}} {{request.query.a.last}} {{request.headers.[X-Label]}} {{request.cookies.sid}} {{request.bodyAsBase64}} {{{request.body}}} {{request.path.[99]}}"}
	req := httptest.NewRequest("POST", "/projects/7/items/42?a=one&a=two", strings.NewReader("{{request.path}}"))
	req.Header.Set("X-Label", "a&b")
	req.Header.Set("Cookie", "sid=xyz")
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	want := "POST /items/42 /items/42?a=one&amp;a=two 42 one two two a&amp;b xyz e3tyZXF1ZXN0LnBhdGh9fQ== {{request.path}} "
	if w.Code != 201 || w.Header().Get("Content-Type") != "text/custom" || w.Body.String() != want {
		t.Fatalf("%d %s %q", w.Code, w.Header(), w.Body.String())
	}
}
func TestTemplateValidationAndBounds(t *testing.T) {
	s := models.RestStub{Name: "render", Path: "/items", Method: "POST", Type: "template"}
	for _, bad := range []string{"{{request.body", "{{notSupported}}", "{{request.query}}"} {
		s.ResponseBody = bad
		if validateRestStub(s) == nil {
			t.Fatal("accepted", bad)
		}
	}
	for _, tc := range []struct {
		source       string
		size, status int
	}{{"{{request.body}}", 1<<20 + 1, 413}, {"{{{request.body}}}", 4, 200}, {strings.Repeat("{{{request.body}}}", 5), 1 << 20, 500}, {"{{request.method}}", 1<<20 + 1, 200}} {
		s.ResponseBody = tc.source
		req := httptest.NewRequest("POST", "/projects/1/items", strings.NewReader(strings.Repeat("x", tc.size)))
		w := httptest.NewRecorder()
		newTestService(&testStore{stubs: []models.RestStub{s}}).ServeStub(w, req)
		if w.Code != tc.status {
			t.Fatal(tc.status, w.Code)
		}
	}
}

func TestJSONPathResponseTemplate(t *testing.T) {
	const order = `{"order":{"id":123456789012345678901,"note":"<x>{{request.method}}","isFree":false},"items":[{"n":1},{"n":2}],"odd}}key":"ok"}`
	for _, tc := range []struct {
		source, body, want string
		status             int
	}{
		{`{{jsonPath request.body "$.order.note"}}`, order, "&lt;x&gt;{{request.method}}", 200},
		{`{{{jsonPath request.body '$.order'}}}`, order, `{"id":123456789012345678901,"isFree":false,"note":"\u003cx\u003e{{request.method}}"}`, 200},
		{`{{ jsonPath request.body '$.order.isFree' }}`, order, "false", 200},
		{`{{jsonPath request.body "$['odd}}key']"}}`, order, "ok", 200},
		{`{{{jsonPath request.body '$.items[?(@.n >= 2)].n'}}}`, order, "[2]", 200},
		{`{{{jsonPath request.body '$.items[*].n'}}}`, order, "[1,2]", 200},
		{`{{{jsonPath request.body '$[*].id'}}}`, `[{"id":123456789012345678901},{"id":null}]`, "[123456789012345678901,null]", 200},
		{`{{jsonPath request.body '$.items[?(@.n < 0)].n'}}`, order, "[]", 200},
		{`{{jsonPath request.body '$.missing'}}`, order, "", 200},
		{`{{jsonPath request.body '$.order.id'}}`, order + " trailing", "", 200},
		{`{{jsonPath request.body '$[*]'}}`, "[" + strings.Repeat("0,", 4096) + "0]", "", 500},
		{`{{jsonPath request.body '$.x'}}`, strings.Repeat("x", 1<<20+1), "", 413},
	} {
		s := models.RestStub{Name: "Order template", Path: "/orders", Method: "POST", Type: "template", ResponseBody: tc.source, ResponseHeaders: `{"X-Order":"{{jsonPath request.body '$.order.id'}}"}`}
		if err := validateRestStub(s); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		newTestService(&testStore{stubs: []models.RestStub{s}}).ServeStub(w, httptest.NewRequest("POST", "/projects/7/orders", strings.NewReader(tc.body)))
		if w.Code != tc.status || (tc.status == 200 && w.Body.String() != tc.want) {
			t.Errorf("%s: got %d %q, want %d %q", tc.source, w.Code, w.Body.String(), tc.status, tc.want)
		}
		if tc.body == order && w.Header().Get("X-Order") != "123456789012345678901" {
			t.Fatal(w.Header())
		}
	}
	for _, source := range []string{`{{jsonPath request.body '$['}}`, `{{jsonPath request.body '$.id' extra}}`, `{{jsonPath request.body $.id}}`, `{{jsonPath request.unknown '$.id'}}`, `{{jsonPath request.body 'id'}}`, `{{jsonPath request.body '$.id}}`} {
		if _, err := parseRequestTemplate(source); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
}

func TestTemplateUsesNamedParametersOfMatchedRoute(t *testing.T) {
	pattern := "/orders/{region}/item-{item.id}"
	compiled, err := models.NewPathTemplateURL(pattern, nil)
	if err != nil {
		t.Fatal(err)
	}
	stub := models.RestStub{ID: 1, Path: pattern, Method: "GET", Type: "template",
		RequestConditions: &models.RequestConditions{URL: compiled},
		ResponseHeaders:   `{"X-Item":"{{request.path.[item.id]}}"}`,
		ResponseBody:      `{{upper request.path.region}}:{{request.path.[item.id]}}:{{#if request.path.unknown}}unknown{{else}}absent{{/if}}`}
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, httptest.NewRequest("GET", "/projects/001/orders/a%2Fb/item-a%26b", nil))
	if w.Code != 200 || w.Body.String() != "A/B:a&amp;b:absent" || w.Header().Get("X-Item") != "a&amp;b" {
		t.Fatal(w.Code, w.Body.String(), w.Header())
	}
	stub.Path = "/orders/{order}"
	stub.RequestConditions = nil
	stub.ResponseBody = `{{request.path.order}}:{{request.path.1}}:{{request.path.[1]}}`
	w = httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, httptest.NewRequest("GET", "/projects/1/orders/next/", nil))
	if w.Code != 200 || w.Body.String() != "next:next:next" {
		t.Fatal(w.Code, w.Body.String())
	}
}
