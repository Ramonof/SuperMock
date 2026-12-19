package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestJournalDataExistsSnapshot(t *testing.T) {
	store := &bindingTestStore{testStore: &testStore{}, data: "sku,origin\ntea,https://catalog.test\ntea,https://catalog.test\n"}
	service := New(nil, store, store, store, store)
	compile := func(query string) (models.JournalMatcher, error) {
		body, _ := json.Marshal(map[string]any{
			"urlPathTemplate": "/stock/{code}",
			"customMatcher":   wireDataExists{Name: "data-exists", Parameters: wireSourceQuery{ID: "inventory", Query: wireDataQuery(query)}},
		})
		req := mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(string(body))), map[string]string{"project_id": "7"})
		opts, err := service.requestJournalOptions(httptest.NewRecorder(), req, false)
		return opts.filter.Custom, err
	}
	match, err := compile(`sku = '{{request.query.sku}}' AND sku = '{{request.path.code}}' AND origin = '{{request.baseUrl}}' ORDER BY sku LIMIT 1 OFFSET 1`)
	if err != nil {
		t.Fatal(err)
	}
	store.data = "sku,origin\ncoffee,http://example.org\n"
	fields := &models.JournalFields{Scheme: "https", Host: "catalog.test", Port: 443, URL: "/stock/tea?sku=tea", Query: map[string][]string{"sku": {"tea"}}}
	entry := models.RestRequestLog{Method: "GET", Path: "/stock/tea", RequestFields: fields}
	check := func(want bool) {
		t.Helper()
		if got, err := match.MatchRecord(context.Background(), entry); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	check(true)
	fields.Query = nil
	check(false)
	fields.Query = map[string][]string{"sku": {"tea"}}
	fields.Scheme = ""
	check(false)
	entry.RequestFields = nil
	check(false)
	if store.project != 7 || store.reads != 1 {
		t.Fatal("CSV was not scoped to a single project snapshot")
	}
	for _, query := range []string{"", "LIMIT 0", "NOT sku = '{{request.query.missing}}'", "sku = '{{request.headers.X-Sku}}'"} {
		match, err = compile(query)
		if err != nil {
			t.Fatal(err)
		}
		check(query == "")
	}
	for _, query := range []string{"no such query", "ORDER BY unknown", "sku = '{{request.body}}'"} {
		if _, err = compile(query); err == nil {
			t.Fatal("accepted", query)
		}
	}
	store.err = sql.ErrNoRows
	if _, err := compile(""); err == nil {
		t.Fatal("accepted missing source")
	}
}

func TestRecordedOriginRequiresCapture(t *testing.T) {
	for field, want := range map[string]string{"scheme": "https", "host": "::1", "port": "8443", "baseUrl": "https://[::1]:8443", "url": "/my path?x=a+b"} {
		if _, ok := recordedOriginOrURL(&models.JournalFields{}, field); ok {
			t.Fatal("invented", field)
		}
		if value, ok := recordedOriginOrURL(&models.JournalFields{Scheme: "https", Host: "::1", Port: 8443, URL: "/my%20path?x=a+b"}, field); !ok || value != want {
			t.Fatal(field, value)
		}
	}
}
