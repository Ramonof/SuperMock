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
