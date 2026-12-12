package rest

import (
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestEquallySpecificRoutesChooseLowestID(t *testing.T) {
	a := models.RestStub{ID: 5, Path: "/users/{id}", Method: "GET", Type: "text", ResponseBody: "first", QueryParams: `{"a":"1","b":"2"}`}
	b := a
	b.ID, b.Path, b.ResponseBody, b.QueryParams = 9, "/users/{name}", "second", `{"b":"2","a":"1"}`
	for _, stubs := range [][]models.RestStub{{a, b}, {b, a}} {
		svc := newTestService(&testStore{stubs: stubs})
		w := httptest.NewRecorder()
		svc.ServeStub(w, httptest.NewRequest("GET", "/projects/1/users/7?a=1&b=2", nil))
		if w.Code != 200 || w.Body.String() != "first" {
			t.Fatalf("status=%d body=%q", w.Code, w.Body)
		}
	}
}
