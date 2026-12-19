package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestActualLocaleImportedDateConditions(t *testing.T) {
	const source = `{"request":{"urlPath":"/book","method":"POST","headers":{"X-Date":{"equalToDateTime":"2024-02-29","actualFormat":"EEEE d MMMM uuuu","actualLocale":"ru_RU"}},"bodyPatterns":[{"matchesJsonPath":{"expression":"$.date","after":"2024-02-28","actualFormat":"d MMM yyyy","actualLocale":"fr"}}]},"response":{"status":201}}`
	var mapping wireMapping
	if err := json.Unmarshal([]byte(source), &mapping); err != nil {
		t.Fatal(err)
	}
	stub, err := mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	exported, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(exported)
	if err != nil || !strings.Contains(string(data), `"actualLocale":"ru_RU"`) || !strings.Contains(string(data), `"actualLocale":"fr"`) {
		t.Fatal(string(data), err)
	}
	svc := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for _, tc := range []struct {
		header, body string
		want         int
	}{
		{"четверг 29 февраля 2024", "29 févr. 2024", 201},
		{"четверг 29 февраля 2024", "28 févr. 2024", 404},
		{"пятница 29 февраля 2024", "29 févr. 2024", 404},
		{"четверг 29 февраля 2024", "29 Feb 2024", 404},
		{"Thursday 29 February 2024", "29 févr. 2024", 404},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/projects/1/book", strings.NewReader(`{"date":"`+tc.body+`"}`))
		req.Header.Set("X-Date", tc.header)
		svc.ServeStub(w, req)
		if w.Code != tc.want {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
}

func TestActualLocaleRequiresDateAndFormat(t *testing.T) {
	for _, input := range []string{`{"equalTo":"a","actualLocale":"fr"}`, `{"before":"now","actualLocale":"fr"}`, `{"after":"now","actualFormat":"yyyy-MM-dd","actualLocale":"?"}`} {
		if json.Unmarshal([]byte(input), new(models.StringMatcher)) == nil {
			t.Fatal(input)
		}
	}
}

func TestLocalizedZoneHeaderMapping(t *testing.T) {
	const input = `{"request":{"method":"GET","urlPath":"/arrival","headers":{"X-Arrival":{"equalToDateTime":"2024-10-27T00:30:00Z","actualFormat":"yyyy-MM-dd HH:mm z VV","actualLocale":"de-DE"}}},"response":{"status":202}}`
	var mapping wireMapping
	if err := json.Unmarshal([]byte(input), &mapping); err != nil {
		t.Fatal(err)
	}
	stub, err := mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	svc := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for text, want := range map[string]int{
		"2024-10-27 02:30 MESZ Europe/Berlin":                         202,
		"2024-10-27 02:30 MEZ Europe/Berlin":                          404,
		"2024-10-27 02:30 MESZ Africa/Johannesburg":                   404,
		"2024-10-27 02:30 Mitteleuropäische Sommerzeit Europe/Berlin": 202,
	} {
		req := httptest.NewRequest("GET", "/projects/1/arrival", nil)
		req.Header.Set("X-Arrival", text)
		w := httptest.NewRecorder()
		svc.ServeStub(w, req)
		if w.Code != want {
			t.Errorf("%s: got %d want %d", text, w.Code, want)
		}
	}
}
