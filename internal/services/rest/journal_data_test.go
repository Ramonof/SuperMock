package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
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
	match, err := compile(`sku = '{{request.query.sku}}' AND sku = '{{request.path.code}}' AND origin = '{{request.baseUrl}}' ORDER BY LOWER(TRIM(sku)) LIMIT 1 OFFSET 1`)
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
	for _, query := range []string{"no such query", "ORDER BY unknown", "ORDER BY LOWER(unknown)", "sku = '{{request.body.unknown}}'"} {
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

type journalUser struct{ models.User }

func (u journalUser) AuthenticateUser(context.Context, string, string) (models.User, error) {
	return u.User, nil
}
func (u journalUser) UserByID(context.Context, int) (models.User, error) { return u.User, nil }

func TestJournalDatabaseRequiresAdministratorBeforeReadingSource(t *testing.T) {
	utils.ConfigureIdentityAuth("test-secret-with-at-least-32-bytes", journalUser{models.User{ID: 2, Username: "reader", Role: "user"}})
	t.Cleanup(func() { utils.ConfigureAuth("", "", "") })
	login := httptest.NewRecorder()
	utils.Authenticate(login, httptest.NewRequest("POST", "/", strings.NewReader(`{"user":"reader","pwd":"fixture"}`)))
	var auth utils.AuthResponse
	if json.Unmarshal(login.Body.Bytes(), &auth) != nil || auth.AccessToken == "" {
		t.Fatal(login.Code)
	}
	store := &previewStore{testStore: &testStore{}}
	service := New(nil, store, store, store, store)
	for _, tc := range []struct {
		handler http.HandlerFunc
		path    string
	}{{service.GetRestRequestLogs, "/"}, {service.GetRestRequestLogs, "/?view=count"}, {service.DeleteFilteredRestRequests, "/remove"}} {
		for _, id := range []string{"database:stock", "project:8:database:stock"} {
			req := mux.SetURLVars(httptest.NewRequest("POST", tc.path, strings.NewReader(`{"customMatcher":{"name":"data-exists","parameters":{"id":"`+id+`"}}}`)), map[string]string{"project_id": "7"})
			req.Header.Set("Role", "admin")
			req.Header.Set("Authorization", "Bearer "+auth.AccessToken)
			out := httptest.NewRecorder()
			utils.AuthMiddleware(tc.handler).ServeHTTP(out, req)
			if out.Code != 403 || store.name != "" {
				t.Fatal(out.Code, out.Body.String(), store.name)
			}
		}
	}
}
