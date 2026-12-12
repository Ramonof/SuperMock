package rest

import (
	"SuperStub/internal/domain/models"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTemplateRendersHeadersAndBodyFromOneRead(t *testing.T) {
	s := models.RestStub{Name: "echo", Path: "/echo", Method: "POST", Type: "template", ResponseBody: "echo={{request.body}}", ResponseHeaders: `{"X-Body":"{{request.body}}","X-Method":"{{request.method}}"}`}
	if err := validateRestStub(s); err != nil {
		t.Fatal(err)
	}
	m, err := mappingFromStub(s)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{imported}}).ServeStub(w, httptest.NewRequest("POST", "/projects/1/echo", strings.NewReader("test")))
	if w.Code != 200 || w.Body.String() != "echo=test" || w.Header().Get("X-Body") != "test" || w.Header().Get("X-Method") != "POST" {
		t.Fatal(w.Code, w.Body.String(), w.Header())
	}
}
func TestTemplateInvalidHeaderBeforeResponse(t *testing.T) {
	s := models.RestStub{Name: "echo", Path: "/echo", Method: "POST", Type: "template", ResponseBody: "success", ResponseHeaders: `{"X-Value":"{{{request.body}}}","X-Other":"initial"}`}
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{s}}).ServeStub(w, httptest.NewRequest("POST", "/projects/1/echo", strings.NewReader("bad\nvalue")))
	if w.Code != 400 || w.Header().Get("X-Other") != "" || strings.Contains(w.Body.String(), "success") {
		t.Fatal(w.Code, w.Body.String(), w.Header())
	}
	for _, bad := range []string{`{"X-A":"{{unsupported}}"}`, `{"{{request.method}}":"a"}`} {
		s.ResponseHeaders = bad
		if validateRestStub(s) == nil {
			t.Fatal(bad)
		}
	}
}
