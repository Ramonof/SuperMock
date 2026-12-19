package rest

import (
	"github.com/gorilla/mux"
	"net/http/httptest"
	"strings"
	"testing"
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
