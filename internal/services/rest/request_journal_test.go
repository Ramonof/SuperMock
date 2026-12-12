package rest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestJournalRejectsInvalidFilters(t *testing.T) {
	service := newTestService(&testStore{})
	for _, query := range []string{
		"limit=0", "limit=501", "status=99", "status=600", "status=two",
		"matched=no", "matched=true&matched=false", "method=", "path=relative",
		"view=approximate", "path=%xx", "unknown=1",
		"search=", "search=%20", "search=%00", "search=%ff", "search=a&search=b",
	} {
		t.Run(query, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/stub-requests?"+query, nil)
			rec := httptest.NewRecorder()
			service.GetRestRequestLogs(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status %d, body %q", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestJournalParsesLiteralSearch(t *testing.T) {
	for _, filtersOnly := range []bool{false, true} {
		options, err := parseJournalQuery("search=%20Q%25_%2B%20&method=get", filtersOnly)
		if err != nil || options.filter.Search != " Q%_+ " || options.filter.Method != "GET" {
			t.Fatal(options, err)
		}
		options, err = parseJournalQuery("bodyContains=%20%09", filtersOnly)
		if err != nil || options.filter.BodyContains != " \t" {
			t.Fatal(options, err)
		}
	}
}

func TestJournalBodyPatternsValidation(t *testing.T) {
	for _, filtersOnly := range []bool{true, false} {
		for _, raw := range []string{"[]", "{}", "null", "[null]", `[{"unknown":"x"}]`, `[{"matches":"("}]`, "[{}]{}"} {
			if _, err := parseJournalQuery("bodyPatterns="+url.QueryEscape(raw), filtersOnly); err == nil {
				t.Fatal(raw)
			}
		}
		o, err := parseJournalQuery("bodyPatterns="+url.QueryEscape(`[{"matchesJsonPath":"$.cart"},{"contains":"tea"}]`), filtersOnly)
		if err != nil || !o.filter.BodyRules.MatchesBody([]byte(`{"cart":"tea"}`)) || o.filter.BodyRules.MatchesBody([]byte(`{"cart":"milk"}`)) {
			t.Fatal(o, err)
		}
	}
}

type filteredDeleteStore struct {
	*testStore
	calls   int
	project string
	filter  models.RequestLogFilter
}

func (s *filteredDeleteStore) DeleteFilteredRestRequests(_ context.Context, project string, filter models.RequestLogFilter) (int64, error) {
	s.calls++
	s.project, s.filter = project, filter
	return 501, nil
}

func TestDeleteFilteredJournalRequiresExplicitSelectors(t *testing.T) {
	for _, tc := range []struct {
		method, query, body string
		want                int
	}{
		{"POST", "?method=get&path=%2Fcart&status=404&matched=false", "", 200},
		{"POST", "?matched=true", "", 200}, {"POST", "", "", 400},
		{"POST", "?matched=false&limit=5", "", 400}, {"POST", "?path=/cart&view=count", "", 400},
		{"POST", "?path=/cart&typo=x", "", 400}, {"POST", "?status=800", "", 400},
		{"POST", "?method=POST", `{"path":"/cart"}`, 400}, {"POST", "?method=GET&method=POST", "", 400},
		{"OPTIONS", "?matched=false", "", 204},
	} {
		store := &filteredDeleteStore{testStore: &testStore{}}
		req := mux.SetURLVars(httptest.NewRequest(tc.method, "/remove"+tc.query, strings.NewReader(tc.body)), map[string]string{"project_id": "8"})
		w := httptest.NewRecorder()
		New(nil, store, store, store, store).DeleteFilteredRestRequests(w, req)
		if w.Code != tc.want {
			t.Fatalf("%s: %d %s", tc.query, w.Code, w.Body.String())
		}
		if w.Code == 200 {
			if store.calls != 1 || store.project != "8" || strings.TrimSpace(w.Body.String()) != `{"deleted":501}` {
				t.Fatal(store, w.Body.String())
			}
			if strings.Contains(tc.query, "method") && (store.filter.Method != "GET" || store.filter.Path != "/cart" || store.filter.Status != 404 || store.filter.Matched == nil || *store.filter.Matched) {
				t.Fatal(store.filter)
			}
		} else if store.calls != 0 {
			t.Fatal("unexpected deletion", tc)
		}
	}
}

type deleteJournalStore struct {
	*testStore
	project int
	id      int64
	deleted bool
	err     error
}

func (s *deleteJournalStore) DeleteRestRequest(_ context.Context, project int, id int64) (bool, error) {
	s.project, s.id = project, id
	return s.deleted, s.err
}

func TestDeleteJournalEntry(t *testing.T) {
	for _, tc := range []struct {
		project, id, query, method string
		deleted                    bool
		err                        error
		status                     int
	}{
		{"7", "9007199254740993", "", "DELETE", true, nil, 204},
		{"7", "9007199254740993", "", "DELETE", false, nil, 404},
		{"7", "9007199254740993", "", "DELETE", false, errors.New("db"), 500},
		{"x", "1", "", "DELETE", false, nil, 400},
		{"7", "0", "", "DELETE", false, nil, 400},
		{"7", "9223372036854775808", "", "DELETE", false, nil, 400},
		{"7", "2", "?matched=true", "DELETE", false, nil, 400},
		{"7", "2", "", "OPTIONS", false, nil, 204},
	} {
		store := &deleteJournalStore{testStore: &testStore{}, deleted: tc.deleted, err: tc.err}
		req := mux.SetURLVars(httptest.NewRequest(tc.method, "/entry"+tc.query, nil), map[string]string{"project_id": tc.project, "request_id": tc.id})
		w := httptest.NewRecorder()
		New(nil, store, store, store, store).DeleteRestRequest(w, req)
		if w.Code != tc.status {
			t.Fatalf("%+v: %d", tc, w.Code)
		}
		if tc.status == 400 || tc.method == "OPTIONS" {
			if store.id != 0 {
				t.Fatal("unexpected delete", tc)
			}
		} else if store.project != 7 || store.id != 9007199254740993 {
			t.Fatal(store.project, store.id)
		}
	}
	b, err := json.Marshal(models.RestRequestLog{ID: 9007199254740993})
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(b, &fields) != nil || string(fields["request_id"]) != `"9007199254740993"` || string(fields["id"]) != "9007199254740993" {
		t.Fatal(string(b), err)
	}
}
