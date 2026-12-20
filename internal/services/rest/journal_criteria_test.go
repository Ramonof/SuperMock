package rest

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestJournalJSONCriteriaComposeWithReadOptions(t *testing.T) {
	const body = `{"urlPathTemplate":"/parcel/{id}","pathParameters":{"id":{"equalTo":"42"}},"headers":{"x-tag":{"equalTo":"west"}},"basicAuthCredentials":{"username":"a","password":"b:c"},"port":443,"method":"GET"}`
	r := httptest.NewRequest("POST", "/?limit=12&view=count", strings.NewReader(body))
	options, err := (&Rest{}).requestJournalOptions(httptest.NewRecorder(), r, false)
	if err != nil {
		t.Fatal(err)
	}
	f := options.filter
	if !options.count || options.limit != 12 || f.Method != "GET" || f.Port != 443 || f.Rules == nil || f.Rules.Headers["X-Tag"].EqualTo == nil || !f.Rules.URL.Accepts("/parcel/42", "") || f.Rules.BasicAuthCredentials.Password != "b:c" {
		t.Fatal("lost JSON criteria")
	}
}

func TestJSONJournalRemovalFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		query, body string
		status      int
	}{
		{"", `{"basicAuthCredentials":{"username":"a","password":"p"}}`, 200},
		{"", `{}`, 400}, {"", `{"method":"ANY"}`, 400}, {"", `null`, 400},
		{"", `{"method":"GET","method":"ANY"}`, 400}, {"", `{"customMatcher":{}}`, 400},
		{"", `{"clientIp":{"equalTo":"192.0.2.1"}}`, 200},
		{"", `{"clientIp":null}`, 400}, {"", `{"clientIp":{}}`, 400},
		{"", `{"clientIp":{"matches":"["}}`, 400}, {"", `{"clientIp":{"equalTo":"a"},"clientIp":null}`, 400},
		{"?clientIp=%FF", "", 400}, {"?clientIp=null", "", 400}, {"?clientIp=", "", 400},
		{"", `{"basicAuthCredentials":null}`, 400}, {"", `{"method":"GET"} {}`, 400},
		{"", `{"method":"` + strings.Repeat("x", 1<<20) + `"}`, 400},
		{"?matched=false", `{"method":"GET"}`, 400},
	} {
		store := &filteredDeleteStore{testStore: &testStore{}}
		r := mux.SetURLVars(httptest.NewRequest("POST", "/remove"+tc.query, strings.NewReader(tc.body)), map[string]string{"project_id": "1"})
		w := httptest.NewRecorder()
		New(nil, store, store, store, store).DeleteFilteredRestRequests(w, r)
		if w.Code != tc.status || (store.calls == 1) != (tc.status == 200) {
			t.Fatalf("status %d, calls %d", w.Code, store.calls)
		}
	}
}

func TestJournalClientIPCriteria(t *testing.T) {
	const matcher = `{"matches":"2001:db8:.*"}`
	query := "clientIp=" + url.QueryEscape(matcher)
	if _, err := parseJournalQuery(query+"&"+query, true); err == nil {
		t.Fatal("duplicate IP matcher")
	}
	options, err := parseJournalQuery(query, false)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/requests/count", strings.NewReader(`{"clientIp":`+matcher+`,"method":"GET","urlPath":"/ip"}`))
	wire, ok := (&Rest{}).wireCriteria(httptest.NewRecorder(), req)
	if !ok || wire.Method != "GET" || wire.Protocol != "http" || wire.Custom == nil {
		t.Fatal(wire)
	}
	for _, filter := range []models.RequestLogFilter{options.filter, wire} {
		if filter.Rules == nil || filter.Rules.ClientIP == nil {
			t.Fatal("missing client IP condition")
		}
		for _, ip := range []string{"", "192.0.2.15", "2001:db8::1"} {
			fields := models.JournalFields{ClientIP: ip}
			if fields.Matches(filter.Rules) != (ip == "2001:db8::1") {
				t.Errorf("unexpected match for %q", ip)
			}
		}
	}
}
