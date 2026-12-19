package rest

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestJournalRoutePatternsComposeWithDataFilters(t *testing.T) {
	store := &bindingTestStore{testStore: &testStore{}, data: "sku\ntea\n"}
	service := New(nil, store, store, store, store)
	const body = `{"methodPattern":"^(POST|PUT)$","pathPattern":"^/orders/[0-9]+$","customMatcher":{"name":"data-exists","parameters":{"id":"stock","query":"sku = '{{jsonPath request.body \"$.sku\"}}'"}}}`
	r := mux.SetURLVars(httptest.NewRequest("POST", "/?limit=1", strings.NewReader(body)), map[string]string{"project_id": "7"})
	options, err := service.requestJournalOptions(httptest.NewRecorder(), r, false)
	if err != nil {
		t.Fatal(err)
	}
	match := options.filter.Custom
	if options.limit != 1 || !match.(*journalRoute).NeedsRequestBody() {
		t.Fatal(options)
	}
	for _, tc := range []struct {
		method, path, raw string
		want              bool
	}{
		{"POST", "/orders/42", `{"sku":"tea"}`, true},
		{"PUT", "/orders/43", `{"sku":"tea"}`, true},
		{"GET", "/orders/42", `{"sku":"tea"}`, false},
		{"POST", "/other/42", `{"sku":"tea"}`, false},
		{"POST", "/orders/42", `{"sku":"milk"}`, false},
	} {
		ok, err := match.MatchRecord(context.Background(), models.RestRequestLog{Method: tc.method, Path: tc.path, RequestBody: &tc.raw})
		if err != nil || ok != tc.want {
			t.Fatal(tc, ok, err)
		}
	}
}

func TestJournalRoutePatternsRejectInvalidInputAndRemoval(t *testing.T) {
	for _, body := range []string{`{"methodPattern":"["}`, `{"pathPattern":""}`, `{"methodPattern":3}`, `{"pathPattern":"a","pathPattern":"b"}`, `{"methodPattern":"` + strings.Repeat("x", 4097) + `"}`} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		if _, err := new(Rest).requestJournalOptions(httptest.NewRecorder(), r, false); err == nil {
			t.Fatal("accepted invalid pattern")
		}
	}
	r := httptest.NewRequest("POST", "/remove", strings.NewReader(`{"methodPattern":".*"}`))
	if _, err := new(Rest).requestJournalOptions(httptest.NewRecorder(), r, true); err == nil {
		t.Fatal("accepted search-only criterion for deletion")
	}
}
