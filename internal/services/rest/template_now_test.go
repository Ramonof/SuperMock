package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
)

func TestNowCalendarMathAndTypedOutput(t *testing.T) {
	req := httptest.NewRequest("GET", "/items?zone=America%2FNew_York", nil)
	r := templateRenderer{instant: time.Date(2024, 3, 9, 17, 0, 0, 123000000, time.UTC), request: newRequestMetadata(req, "/items")}
	got, err := r.render(`{{now}};{{now timezone=request.query.zone.first offset='1 day' format='yyyy-MM-dd HH:mm:ss Z'}};{{now timezone=request.query.zone.first offset='24 hours' format='HH:mm Z'}};{{eq (now format='unix') 1710003600}}`, 1024)
	if err != nil || got != "2024-03-09T17:00:00.123Z;2024-03-10 13:00:00 -0400;13:00 -0400;true" {
		t.Fatal(got, err)
	}
	r.instant = time.Date(2024, 1, 31, 0, 1, 2, 0, time.UTC)
	got, err = r.render(`{{now offset='1 month' format="EEEE, MMM d yyyy 'at' hh:mm a XXX"}}`, 256)
	if err != nil || got != "Thursday, Feb 29 2024 at 12:01 AM Z" {
		t.Fatal(got, err)
	}
	for _, source := range []string{"{{now timezone='Not/AZone'}}", "{{now offset='2 fortnights'}}", "{{now format='yyyy-jj'}}", "{{now offset='1 day' offset='2 days'}}"} {
		if _, err := parseRequestTemplate(source); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
}

func TestNowWireMappingReturnsOneInstantInHeaderAndBody(t *testing.T) {
	s := models.RestStub{Name: "clock", Method: "GET", Path: "/clock", Type: "template", ResponseHeaders: `{"X-Time":"{{now format='epoch'}}"}`, ResponseBody: `{{now format='epoch'}}|{{now format='unix'}}`}
	m, err := mappingFromStub(s)
	if err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().UnixMilli()
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, httptest.NewRequest("GET", "/projects/1/clock", nil))
	ms, err := strconv.ParseInt(w.Header().Get("X-Time"), 10, 64)
	if w.Code != 200 || err != nil || ms < start || ms > time.Now().UnixMilli() {
		t.Fatal(w.Result(), err)
	}
	want := strconv.FormatInt(ms, 10) + "|" + strconv.FormatInt(ms/1000, 10)
	if w.Body.String() != want {
		t.Fatalf("%q want %q", w.Body.String(), want)
	}
	jsonBody, err := RenderMessageTemplate(`{"time":{{now format='unix'}}}`, httptest.NewRequest("POST", "/clock", nil), []byte("{}"))
	var reply struct{ Time int64 }
	if err != nil || json.Unmarshal(jsonBody, &reply) != nil || reply.Time < start/1000 || reply.Time > time.Now().Unix() {
		t.Fatal(string(jsonBody), err)
	}
}

func TestParseDateWithEraInResponse(t *testing.T) {
	r := templateRenderer{}
	got, err := r.render(`{{dateFormat (parseDate '15 Mar 0044 BC' format='dd MMM yyyy G') 'G yyyy-MM-dd'}}`, 128)
	if err != nil || got != "BC 0044-03-15" {
		t.Fatal(got, err)
	}
}

func TestRenderNamedZoneAndParsePacificDate(t *testing.T) {
	r := templateRenderer{instant: time.Date(2024, 7, 1, 12, 0, 0, 0, time.UTC)}
	got, err := r.render(`{{now timezone='America/Los_Angeles' format='HH:mm zzzz'}}|{{parseDate '2024-01-01 22:00 PST' format='yyyy-MM-dd HH:mm z'}}`, 256)
	if err != nil || got != "05:00 Pacific Daylight Time|2024-01-02T06:00:00Z" {
		t.Fatal(got, err)
	}
}
