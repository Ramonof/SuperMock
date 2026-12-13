package rest

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestRelativeIndexesInRequestValues(t *testing.T) {
	stub := models.RestStub{Name: "Relative positions", Method: "GET", Path: "/relative", Type: "template",
		ResponseBody:    `{{request.query.tag.[-1]}}/{{request.query.tag.-2}}/{{request.query.tag.[-3]}}/{{eq request.query.tag.[-4] null}}/{{eq request.query.blank.[-1] ''}}/{{request.headers.x-item.[-2]}}/{{request.cookies.item.-1}}`,
		ResponseHeaders: `{"X-Final":"{{request.headers.[X-Item].[-1]}}"}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/projects/1/relative?tag=a&tag=b&tag=c&blank=", nil)
	r.Header.Add("X-Item", "one")
	r.Header.Add("X-Item", "two")
	r.AddCookie(&http.Cookie{Name: "item", Value: "red"})
	r.AddCookie(&http.Cookie{Name: "item", Value: "blue"})
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, r)
	if got := w.Body.String(); w.Code != 200 || got != "c/b/a/true/true/one/blue" || w.Header().Get("X-Final") != "two" {
		t.Fatal(w.Code, got, w.Header())
	}
	for _, expr := range []string{"request.query.tag.[--1]", "request.query.tag.[-999999999999999999999]"} {
		if ValidateMessageTemplate("{{"+expr+"}}") == nil {
			t.Fatal(expr)
		}
	}
}
