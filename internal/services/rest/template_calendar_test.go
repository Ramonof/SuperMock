package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestTruncateDateCalendarBoundaries(t *testing.T) {
	r := templateRenderer{}
	for boundary, want := range map[string]string{
		"first minute of hour":    "2024-02-14T15:00:00Z",
		"first hour of day":       "2024-02-14T00:00:00Z",
		"first day of month":      "2024-02-01T00:00:00Z",
		"first day of next month": "2024-03-01T00:00:00Z",
		"last day of month":       "2024-02-29T00:00:00Z",
		"first day of year":       "2024-01-01T00:00:00Z",
		"first day of next year":  "2025-01-01T00:00:00Z",
		"last day of year":        "2024-12-31T00:00:00Z",
	} {
		got, err := r.render("{{date (truncateDate (parseDate '2024-02-14T15:42:31.009Z') '"+boundary+"')}}", 256)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", boundary, got, err, want)
		}
	}
	for _, source := range []string{`{{truncateDate '2024-02-14'}}`, `{{truncateDate '2024-02-14' 'unknown'}}`, `{{truncateDate '2024-02-14' 'last day of year' 'last day of month'}}`} {
		if _, err := parseRequestTemplate(source); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
}

func TestTruncateDateResponseAndLocalMidnight(t *testing.T) {
	stub := models.RestStub{Name: "month end", Path: "/calendar", Method: "GET", Type: "template", ResponseBody: `{{truncateDate (parseDate request.headers.MyDate) request.query.boundary.first}}`}
	req := httptest.NewRequest("GET", "/projects/1/calendar?boundary=last+day+of+month", nil)
	req.Header.Set("MyDate", "2021-06-14T00:00:00Z")
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "Wed Jun 30 00:00:00 UTC 2021" {
		t.Fatal(w.Code, w.Body.String())
	}
	r := templateRenderer{}
	got, err := r.render(`{{date (truncateDate (date '2024-03-10T17:00:00Z' timezone='America/New_York') 'first hour of day')}}`, 256)
	if err != nil || got != "2024-03-10T05:00:00Z" {
		t.Fatal(got, err)
	}
}

func TestDateFormatStylesAndCustomPattern(t *testing.T) {
	req := httptest.NewRequest("GET", "/calendar?style=short", nil)
	req.Header.Set("MyDate", "2020-01-01T11:11:11Z")
	r := templateRenderer{request: newRequestMetadata(req, "/calendar")}
	for arg, want := range map[string]string{
		"'full'":                    "Wednesday, January 1, 2020",
		"'long'":                    "January 1, 2020",
		"'medium'":                  "Jan 1, 2020",
		"request.query.style.first": "1/1/20",
		"format='yyyy-MM-dd HH:mm'": "2020-01-01 11:11",
	} {
		got, err := r.render("{{dateFormat (parseDate request.headers.MyDate) "+arg+"}}", 256)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", arg, got, err, want)
		}
	}
	for _, arg := range []string{"'unknown'", "'short' format='yyyy'", "format='yyyy' 'short'", "format='qq'"} {
		if _, err := parseRequestTemplate("{{dateFormat '2020-01-01' " + arg + "}}"); err == nil {
			t.Errorf("accepted %s", arg)
		}
	}
}

func TestDateWithOffsetsAcrossDaylightSavingTime(t *testing.T) {
	req := httptest.NewRequest("POST", "/appointments?zone=America%2FNew_York", nil)
	req.Header.Set("MyDate", "2024-03-09T17:00:00Z")
	body, err := RenderMessageTemplate(`{"day":"{{date (parseDate request.headers.MyDate) offset='1 day' timezone=request.query.zone.first format='yyyy-MM-dd HH:mm Z'}}","hours":"{{date (parseDate request.headers.MyDate) offset='24 hours' timezone=request.query.zone.first format='HH:mm Z'}}","ms":{{date (parseDate -1 format='epoch') format='epoch'}}}`, req, nil)
	var result struct {
		Day, Hours string
		Ms         int
	}
	if err != nil || json.Unmarshal(body, &result) != nil || result.Day != "2024-03-10 13:00 -0400" || result.Hours != "13:00 -0400" || result.Ms != -1 {
		t.Fatal(string(body), err)
	}
}

func TestDateNestedCalendarMath(t *testing.T) {
	r := templateRenderer{}
	got, err := r.render(`{{date (date '2024-01-31' offset='1 month' format='MMM') offset='-1 day'}}`, 256)
	if err != nil || got != "2024-02-28T00:00:00Z" {
		t.Fatal(got, err)
	}
	for _, source := range []string{`{{date}}`, `{{date '2024-01-01' timezone='Unknown/City'}}`, `{{date 'unknown'}}`} {
		if v, err := r.render(source, 256); err == nil {
			t.Errorf("accepted %s as %q", source, v)
		}
	}
}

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
		`{{parseDate '2024-02-29T00:15:00+02:00'}}`:                                   "2024-02-29T00:15:00+02:00",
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

func TestDateFormatPositionalPatternInResponse(t *testing.T) {
	req := httptest.NewRequest("GET", "/projects/1/calendar?pattern=dd%2FMM%2Fyyyy", nil)
	stub := models.RestStub{Name: "format date", Path: "/calendar", Type: "template", Method: "GET",
		ResponseHeaders: `{"X-Day":"{{dateFormat (parseDate '2024-02-29') 'EEEE'}}"}`,
		ResponseBody:    `{{dateFormat '2024-02-29' request.query.pattern.first}}`}
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Header().Get("X-Day") != "Thursday" || w.Body.String() != "29/02/2024" {
		t.Fatal(w.Code, w.Header(), w.Body.String())
	}
	for _, pattern := range []string{"qqq", "yyyy-MM-dd'"} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Pattern", pattern)
		r := templateRenderer{request: newRequestMetadata(req, "/")}
		if _, err := r.render(`{{dateFormat '2024-02-29' request.headers.Pattern.first}}`, 128); err == nil {
			t.Errorf("accepted invalid dynamic pattern %q", pattern)
		}
	}
}

func TestParseWeekDateInImportedStub(t *testing.T) {
	stub := models.RestStub{Name: "scheduled week", Path: "/week", Method: "GET", Type: "template",
		ResponseBody: `{{date (parseDate request.query.date.first format='YYYY ww u HH:mm XXX') format='yyyy-MM-dd HH:mm'}}`}
	mapping, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/projects/1/week?date=2024+01+7+23%3A45+-02%3A00", nil)
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "2024-01-01 01:45" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestParseMonthlyScheduleFromRequest(t *testing.T) {
	req := httptest.NewRequest("GET", "/projects/1/calendar", nil)
	req.Header.Set("Schedule", "2024-February 5 Thursday")
	stub := models.RestStub{Name: "monthly schedule", Path: "/calendar", Method: "GET", Type: "template", ResponseBody: `{{dateFormat (parseDate request.headers.Schedule format='yyyy-MMMM F EEEE') 'yyyy-MM-dd'}}`}
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "2024-02-29" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestParseClockHoursInResponse(t *testing.T) {
	for _, tc := range []struct{ pattern, text, want string }{
		{"kk:mm", "24:15", "00:15"}, {"K:mm a", "0:15 PM", "12:15"}, {"K:mm", "0:15", "00:15"}, {"h:mm", "12:15", "00:15"},
		{"HH K a:mm", "23 11 PM:37", "23:37"}, {"a k:mm", "AM 24:57", "00:57"},
	} {
		req := httptest.NewRequest("GET", "/projects/1/clock", nil)
		req.Header.Set("Stamp", "2024-02-29 "+tc.text)
		req.Header.Set("Pattern", "yyyy-MM-dd "+tc.pattern)
		stub := models.RestStub{Name: "clock", Path: "/clock", Method: "GET", Type: "template",
			ResponseBody: `{{dateFormat (parseDate request.headers.Stamp format=request.headers.Pattern.first) 'yyyy-MM-dd HH:mm'}}`}
		w := httptest.NewRecorder()
		newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
		if w.Code != 200 || w.Body.String() != "2024-02-29 "+tc.want {
			t.Errorf("%s: %d %s", tc.pattern, w.Code, w.Body.String())
		}
	}
	for _, tc := range []struct{ pattern, input string }{
		{"k", "0"}, {"k", "25"}, {"K a", "12 PM"}, {"H K", "23 10"}, {"k a", "24 PM"}, {"K h", "0 1"},
	} {
		p, err := models.NewTemplateDateParser("yyyy-MM-dd " + tc.pattern)
		if err != nil {
			t.Fatal(err)
		}
		if stamp, err := p.Parse("2024-02-29 " + tc.input); err == nil {
			t.Errorf("accepted %s %s -> %s", tc.pattern, tc.input, stamp)
		}
	}
}

func TestParseTimeWithoutDateInResponse(t *testing.T) {
	req := httptest.NewRequest("GET", "/projects/1/time", nil)
	req.Header.Set("Clock", "00:30 +0200")
	stub := models.RestStub{Name: "time only", Path: "/time", Method: "GET", Type: "template", ResponseBody: `{{parseDate request.headers.Clock format='HH:mm Z'}}`}
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "1969-12-31T22:30:00Z" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestParseDateReadsPaddedMilliseconds(t *testing.T) {
	r := templateRenderer{}
	got, err := r.render(`{{date (parseDate (dateFormat (parseDate '2024-02-29T00:07:08.009Z') format='yyyyy-MM-dd HHH:mm:ss.SSSSSS') format='yyyyy-MM-dd HHH:mm:ss.SSSSSS')}}`, 256)
	if err != nil || got != "2024-02-29T00:07:08.009Z" {
		t.Fatal(got, err)
	}
}

func TestISODateParsedHeaderAndBody(t *testing.T) {
	stub := models.RestStub{Name: "calendar", Method: "GET", Path: "/clock", Type: "template",
		ResponseHeaders: `{"X-Parsed":"{{parseDate request.headers.Stamp}}"}`,
		ResponseBody:    `{{val (parseDate request.headers.Stamp) assign='stamp'}}{{date stamp format='yyyy-MM-dd HH:mm:ss.SSS Z'}}|{{date stamp timezone='UTC' format='yyyy-MM-dd HH:mm:ss.SSS Z'}}`}
	req := httptest.NewRequest("GET", "/projects/1/clock", nil)
	req.Header.Set("Stamp", "2024-02-29T00:15:00.456789+02:00")
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Header().Get("X-Parsed") != "2024-02-29T00:15:00+02:00" || w.Body.String() != "2024-02-29 00:15:00.456 +0200|2024-02-28 22:15:00.456 +0000" {
		t.Fatal(w.Code, w.Header(), w.Body)
	}
}
