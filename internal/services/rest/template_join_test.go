package rest

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
)

func TestJoinImportedMapping(t *testing.T) {
	stub := models.RestStub{Name: "join", Type: "template", Method: "POST", Path: "/labels",
		ResponseHeaders: `{"X-Labels":"{{join request.query.tag '|' prefix='[' suffix=']'}}"}`,
		ResponseBody:    `{{join (jsonPath request.body '$.labels') request.query.sep.first}} / {{join 'id' 10 true ':'}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/projects/1/labels?tag=east&tag=west&sep=%2B", strings.NewReader(`{"labels":["old",null,"new"]}`))
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Header().Get("X-Labels") != "[east|west]" || w.Body.String() != "old++new / id:10:true" {
		t.Fatal(w.Code, w.Header(), w.Body.String())
	}
}

func TestJoinNestedHelpersAndLimits(t *testing.T) {
	r := templateRenderer{instant: time.Date(2024, 2, 28, 12, 0, 0, 0, time.UTC), bodyRead: true, body: `{"empty":[]}`}
	for source, want := range map[string]string{
		`{{now offset=(join (randomInt lower=1 upper=2) ' days' '') format='yyyy-MM-dd'}}`:                  "2024-02-29",
		`{{#if (join (jsonPath request.body '$.empty') ',' prefix='[' suffix=']')}}bad{{else}}empty{{/if}}`: "empty",
		`{{eq (join '' 'x' '-') '-x'}}`:                             "true",
		`{{join 'A' 'B' ',' prefix=(join 'x' 'y' '-') suffix='!'}}`: "x-yA,B!",
	} {
		got, err := r.render(source, 256)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", source, got, err, want)
		}
	}
	for _, source := range []string{`{{join 'x'}}`, `{{join 'x' 'y' 12}}`, `{{join 'x' ',' suffix='a' suffix='b'}}`, `{{join 'x' ',' pad='a'}}`} {
		if got, err := r.render(source, 256); err == nil {
			t.Errorf("accepted %s as %q", source, got)
		}
	}
	if _, err := r.render(`{{join 'ab' 'cd' ','}}`, 4); err == nil {
		t.Fatal("accepted oversized value")
	}
}
