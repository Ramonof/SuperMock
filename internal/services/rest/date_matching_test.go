package rest

import (
	"SuperStub/internal/domain/models"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestDateMappingDispatchAndRoundTrip(t *testing.T) {
	const source = `{"request":{"method":"POST","urlPath":"/book","queryParameters":{"on":{"equalToDateTime":"2024-02-29","actualFormat":"dd/MM/yyyy"}},"headers":{"X-Booked":{"before":"2024-03-01T00:00:00Z"}},"bodyPatterns":[{"matchesJsonPath":{"expression":"$.expiry","after":"2024-03-01"}}]},"response":{"status":201}}`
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
	before, _ := json.Marshal(mapping.Request)
	after, _ := json.Marshal(exported.Request)
	var want, got any
	json.Unmarshal(before, &want)
	json.Unmarshal(after, &got)
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("mapping %s became %s", before, after)
	}
	s := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for _, tc := range []struct {
		query, header, body string
		status              int
	}{
		{"29/02/2024", "2024-03-01T00:30:00+01:00", "2024-03-02", 201},
		{"29/02/2024", "2024-03-01T01:00:00+01:00", "2024-03-02", 404},
		{"29/02/2024", "2024-02-29", "2024-03-01", 404},
		{"2024-02-29", "2024-02-29", "2024-03-02", 404},
	} {
		r := httptest.NewRequest("POST", "/projects/1/book?on="+tc.query, strings.NewReader(`{"expiry":"`+tc.body+`"}`))
		r.Header.Set("X-Booked", tc.header)
		w := httptest.NewRecorder()
		s.ServeStub(w, r)
		if w.Code != tc.status {
			t.Errorf("%v returned %d", tc, w.Code)
		}
	}
}

func TestZonedCustomDateFormatFromMapping(t *testing.T) {
	const pattern = "EEE, dd MMM uuuu HH:mm[:ss] XXX"
	source := `{"request":{"method":"GET","urlPath":"/due","headers":{"X-Due":{"equalToDateTime":"2024-02-29T18:30:00Z","actualFormat":"` + pattern + `"}}},"response":{"status":202}}`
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
	b, err := json.Marshal(exported)
	if err != nil || !strings.Contains(string(b), pattern) {
		t.Fatal(string(b), err)
	}
	s := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for _, tc := range []struct {
		header string
		code   int
	}{
		{"Fri, 01 Mar 2024 00:00 +05:30", 202},
		{"Thu, 29 Feb 2024 18:30:00 Z", 202},
		{"Fri, 01 Mar 2024 00:00 +04:30", 404},
		{"Thu, 01 Mar 2024 00:00 +05:30", 404},
	} {
		req := httptest.NewRequest("GET", "/projects/1/due", nil)
		req.Header.Set("X-Due", tc.header)
		w := httptest.NewRecorder()
		s.ServeStub(w, req)
		if w.Code != tc.code {
			t.Errorf("%s: got %d want %d", tc.header, w.Code, tc.code)
		}
	}
}

func TestImportedWeekDateSelectsStub(t *testing.T) {
	const source = `{"request":{"method":"GET","urlPath":"/due","headers":{"X-Due":{"equalToDateTime":"2024-01-01T01:00:00Z","actualFormat":"YYYY-'W'ww-e HH:mm XXX"}}},"response":{"status":202}}`
	var mapping wireMapping
	if err := json.Unmarshal([]byte(source), &mapping); err != nil {
		t.Fatal(err)
	}
	stub, err := mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	s := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for text, status := range map[string]int{"2024-W01-1 23:00 -02:00": 202, "2024-W01-2 01:00 Z": 202, "2024-W01-7 01:00 Z": 404, "2024-W53-1 01:00 Z": 404} {
		req := httptest.NewRequest("GET", "/projects/1/due", nil)
		req.Header.Set("X-Due", text)
		w := httptest.NewRecorder()
		s.ServeStub(w, req)
		if w.Code != status {
			t.Errorf("%s: got %d want %d", text, w.Code, status)
		}
	}
}

func TestLastWeekDateAdjustmentInMatcher(t *testing.T) {
	const source = `{"request":{"method":"GET","urlPath":"/due","queryParameters":{"week":{"equalToDateTime":"2024-12-28","actualFormat":"YYYY-ww-e"}}},"response":{"status":200}}`
	var mapping wireMapping
	if err := json.Unmarshal([]byte(source), &mapping); err != nil {
		t.Fatal(err)
	}
	stub, err := mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	s := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for value, status := range map[string]int{"2024-52-7": 200, "2024-53-7": 200, "2024-54-7": 404, "2024-53-6": 404} {
		req := httptest.NewRequest("GET", "/projects/1/due?week="+value, nil)
		w := httptest.NewRecorder()
		s.ServeStub(w, req)
		if w.Code != status {
			t.Errorf("%s: got %d want %d", value, w.Code, status)
		}
	}
}

func TestImportedTimestampDateConditions(t *testing.T) {
	const source = `{"request":{"method":"GET","urlPath":"/time","headers":{"X-Seconds":{"equalToDateTime":"1970-01-01T01:00:01+01:00","actualFormat":"unix"}},"queryParameters":{"ms":{"after":"1970-01-01T00:00:00.999Z","actualFormat":"epoch"}}},"response":{"status":201}}`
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
	stub, err = exported.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	s := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for _, tc := range []struct {
		sec, ms string
		status  int
	}{{"1", "1000", 201}, {"1", "999", 404}, {"1000", "1000", 404}, {"1", "invalid", 404}} {
		req := httptest.NewRequest("GET", "/projects/1/time?ms="+tc.ms, nil)
		req.Header.Set("X-Seconds", tc.sec)
		w := httptest.NewRecorder()
		s.ServeStub(w, req)
		if w.Code != tc.status {
			t.Errorf("%v: %d", tc, w.Code)
		}
	}
}

func TestClockHoursAndOptionalSecondsInMapping(t *testing.T) {
	const source = `{"request":{"method":"GET","urlPath":"/due","headers":{"X-Local":{"equalToDateTime":"2024-02-29T00:15:00","actualFormat":"uuuu-MM-dd kk:mm[:ss]"},"X-Remote":{"equalToDateTime":"2024-02-29T10:15:00Z","actualFormat":"uuuu-MM-dd K:mm a XXX"}}},"response":{"status":202}}`
	var mapping wireMapping
	if err := json.Unmarshal([]byte(source), &mapping); err != nil {
		t.Fatal(err)
	}
	stub, err := mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	s := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for _, tc := range []struct {
		local, remote string
		status        int
	}{
		{"24:15", "0:15 PM +02:00", 202}, {"24:15:00", "0:15 PM +02:00", 202}, {"24:15:01", "0:15 PM +02:00", 404}, {"24:15", "0:15 AM +02:00", 404}, {"24:15", "12:15 PM +02:00", 404},
	} {
		req := httptest.NewRequest("GET", "/projects/1/due", nil)
		req.Header.Set("X-Local", "2024-02-29 "+tc.local)
		req.Header.Set("X-Remote", "2024-02-29 "+tc.remote)
		w := httptest.NewRecorder()
		s.ServeStub(w, req)
		if w.Code != tc.status {
			t.Errorf("%v got %d", tc, w.Code)
		}
	}
}

func TestDateMappingSecondPrecisionOffset(t *testing.T) {
	var m wireMapping
	if err := json.Unmarshal([]byte(`{"request":{"method":"GET","urlPath":"/due","headers":{"X-Due":{"equalToDateTime":"2024-02-29T23:59:59Z","actualFormat":"uuuu-MM-dd HH:mm:ss XXXXX"}}},"response":{"status":202}}`), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	service := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for value, status := range map[string]int{"2024-03-01 00:00:14 +00:00:15": 202, "2024-03-01 00:00:14 +00:00:14": 404, "2024-02-29 23:59:59 Z": 202, "2024-03-01 00:00:14 +000015": 404} {
		req := httptest.NewRequest("GET", "/projects/1/due", nil)
		req.Header.Set("X-Due", value)
		w := httptest.NewRecorder()
		service.ServeStub(w, req)
		if w.Code != status {
			t.Errorf("%s got %d", value, w.Code)
		}
	}
}

func TestMatchNanoOfDayInJSONBody(t *testing.T) {
	var m wireMapping
	if err := json.Unmarshal([]byte(`{"request":{"method":"POST","urlPath":"/samples","bodyPatterns":[{"matchesJsonPath":{"expression":"$.stamp","equalToDateTime":"2024-02-29T12:00:00.000000001Z","actualFormat":"uuuu-MM-dd N XXX"}}]},"response":{"status":201}}`), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	service := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for stamp, status := range map[string]int{"43200000000001 Z": 201, "46800000000001 +01:00": 201, "43200000000000 Z": 404, "43200000000002 Z": 404, "86400000000000 Z": 404} {
		req := httptest.NewRequest("POST", "/projects/1/samples", strings.NewReader(`{"stamp":"2024-02-29 `+stamp+`"}`))
		w := httptest.NewRecorder()
		service.ServeStub(w, req)
		if w.Code != status {
			t.Errorf("%s got %d", stamp, w.Code)
		}
	}
}

func TestISODateDispatchAcrossOverlap(t *testing.T) {
	const rule = `{"request":{"method":"GET","urlPath":"/late","headers":{"X-Time":{"after":"2024-10-27T02:00+01:00[Europe/Paris]"}},"queryParameters":{"wall":{"equalToDateTime":"2024-10-27T02:30"}}},"response":{"status":202}}`
	var mapping wireMapping
	if err := json.Unmarshal([]byte(rule), &mapping); err != nil {
		t.Fatal(err)
	}
	stub, err := mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	service := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for stamp, status := range map[string]int{"2024-10-27T02:30+02:00[Europe/Paris]": 404, "2024-10-27T02:30+01:00[Europe/Paris]": 202, "2024-10-27T01:30z": 202, "2024-10-27T02:30+01:00[Bad/Zone]": 404} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/projects/1/late?wall=2024-10-27T01:30Z[Europe/Paris]", nil)
		req.Header.Set("X-Time", stamp)
		service.ServeStub(w, req)
		if w.Code != status {
			t.Errorf("%s: %d %s", stamp, w.Code, w.Body)
		}
	}
}

func TestHTTPDateHeaderDispatchAndResponse(t *testing.T) {
	var mapping wireMapping
	if err := json.Unmarshal([]byte(`{"request":{"method":"GET","urlPath":"/modified","headers":{"If-Modified-Since":{"before":"1 Mar 2024 00:00 GMT"}}},"response":{"status":200,"transformers":["response-template"],"body":"{{date (parseDate request.headers.If-Modified-Since) timezone='UTC' format='yyyy-MM-dd HH:mm'}}"}}`), &mapping); err != nil {
		t.Fatal(err)
	}
	stub, err := mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	service := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for value, code := range map[string]int{"Fri, 1 Mar 2024 00:30 +0100": 200, "Fri, 1 Mar 2024 00:30 -0100": 404, "Thu, 1 Mar 2024 00:30 +0100": 404} {
		req := httptest.NewRequest("GET", "/projects/1/modified", nil)
		req.Header.Set("If-Modified-Since", value)
		w := httptest.NewRecorder()
		service.ServeStub(w, req)
		if w.Code != code || code == 200 && w.Body.String() != "2024-02-29 23:30" {
			t.Errorf("%s: %d %s", value, w.Code, w.Body)
		}
	}
}
