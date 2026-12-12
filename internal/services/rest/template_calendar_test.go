package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestParseDateFromImportedResponseTemplate(t *testing.T) {
	stub := models.RestStub{Name: "calendar", Path: "/calendar", Method: "POST", Type: "template",
		ResponseHeaders: `{"X-Parsed":"{{parseDate request.headers.MyDate format=request.query.format.first}}"}`,
		ResponseBody:    `{{parseDate (jsonPath request.body '$.ms') format='epoch'}}|{{parseDate -1 format='unix'}}`}
	mapping, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/projects/1/calendar?format=dd%2FMM%2Fyyyy", strings.NewReader(`{"ms":1577964091000}`))
	req.Header.Set("MyDate", "10/11/2021")
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Header().Get("X-Parsed") != "2021-11-10T00:00:00Z" || w.Body.String() != "2020-01-02T11:21:31Z|1969-12-31T23:59:59Z" {
		t.Fatal(w.Code, w.Header(), w.Body.String())
	}
}

func TestParseDateInputs(t *testing.T) {
	r := templateRenderer{}
	for source, want := range map[string]string{
		`{{parseDate '2024-02-29T00:15:00+02:00'}}`:                                   "2024-02-28T22:15:00Z",
		`{{parseDate '29.Feb.2024 11:31:22.7 PM' format='dd.MMM.yyyy hh:mm:ss.S a'}}`: "2024-02-29T23:31:22.007Z",
		`{{parseDate '-1' format='epoch'}}`:                                           "1969-12-31T23:59:59.999Z",
	} {
		got, err := r.render(source, 1024)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", source, got, err, want)
		}
	}
	for _, source := range []string{`{{parseDate}}`, `{{parseDate 'x' timezone='UTC'}}`, `{{parseDate 'x' format='qq'}}`, `{{parseDate '2023-02-29'}}`, `{{parseDate 1.5 format='epoch'}}`, `{{parseDate 9223372036854775807 format='unix'}}`} {
		if v, err := r.render(source, 1024); err == nil {
			t.Errorf("accepted %s as %q", source, v)
		}
	}
}
