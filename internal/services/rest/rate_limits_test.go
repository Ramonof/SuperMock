package rest

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestRateLimitMappingRoundTrip(t *testing.T) {
	var mapping wireMapping
	err := json.Unmarshal([]byte(`{"request":{"urlPath":"/rate","method":"GET"},"response":{"transformers":["rate-limit","response-template"],"transformerParameters":{"rateLimitName":"shared"},"body":"{{request.method}}"}}`), &mapping)
	if err != nil {
		t.Fatal(err)
	}
	stub, err := mapping.stub(2)
	if err != nil || stub.RateLimitName == nil || *stub.RateLimitName != "shared" || stub.Type != "template" {
		t.Fatal(stub, err)
	}
	variant := variantFromStub(stub)
	rebuilt, err := mappingFromStub(variant.stub(2, "/rate", "GET"))
	if err != nil || rebuilt.Response.Parameters.RateLimitName != "shared" || !reflect.DeepEqual(rebuilt.Response.Transformers, []string{"response-template", "rate-limit"}) {
		t.Fatal(rebuilt, err)
	}
	for _, list := range [][]string{nil, {"response-template"}, {"rate-limit", "rate-limit"}} {
		mapping.Response.Transformers = list
		if _, err := mapping.stub(2); err == nil {
			t.Fatalf("accepted stray parameters or duplicate transformer: %v", list)
		}
	}
	mapping.Response.Transformers = []string{"rate-limit"}
	mapping.Response.Parameters = nil
	if _, err := mapping.stub(2); err == nil {
		t.Fatal("accepted missing rate limit name")
	}
}

type exhaustedStore struct{ testStore }

func (s *exhaustedStore) SelectRestScenario(_ context.Context, _ int, candidates []models.RestStub, _ bool) (models.RestStub, bool, error) {
	return candidates[0], true, &models.RateLimitExceeded{RetryAfter: 15}
}

func TestRateLimitRejectionIsMatchedAndJournaled(t *testing.T) {
	store := &exhaustedStore{}
	store.stubs = []models.RestStub{{ID: 9, Method: "GET", Path: "/limited", EffectiveRateLimit: "shared", Type: "text", ResponseBody: "original"}}
	s := New(nil, store, store, store, store)
	w := httptest.NewRecorder()
	s.ServeStub(w, httptest.NewRequest("GET", "/projects/3/limited", nil))
	if w.Code != 429 || w.Header().Get("Retry-After") != "15" || w.Body.String() == "original" || len(store.logs) != 1 {
		t.Fatal(w.Code, w.Header(), store.logs)
	}
	entry := store.logs[0]
	if entry.Status != 429 || !entry.Matched || entry.ProjectID != 3 || entry.StubID == nil || *entry.StubID != 9 {
		t.Fatal(entry)
	}
}

func TestRateLimitSettingsValidation(t *testing.T) {
	for _, raw := range []string{`{}`, `{"default":"missing","rateLimits":{}}`, `{"rateLimits":{"a":{"rate":0,"unit":"days"}}}`,
		`{"rateLimits":{"a":{"rate":10,"unit":"invalid"}}}`, `{"rateLimits":{"a":{"rate":1,"unit":"minutes","burst":-1}}}`,
		`{"rateLimits":{" ":{"rate":1,"unit":"seconds"}}}`} {
		var settings models.RateLimits
		if err := json.Unmarshal([]byte(raw), &settings); err != nil || settings.Validate() == nil {
			t.Fatal(raw, err)
		}
	}
}

// The embedded nil store makes any database call fail the test.
type unusedRateLimitStore struct {
	*testStore
	rateLimitStore
}

func TestInvalidItemRequestsCannotReplaceCollection(t *testing.T) {
	store := &unusedRateLimitStore{testStore: &testStore{}}
	service := New(nil, store, store, store, store)
	for _, tc := range []struct{ method, pathName, query, body string }{
		{"PUT", "", "?id=", `{"rateLimits":{}}`},
		{"PUT", "", "?id=one&id=two", `{"rateLimits":{}}`},
		{"PUT", "", "?id=%zz", `{"rateLimits":{}}`},
		{"DELETE", "one", "?id=two", ""},
		{"PUT", "one", "", `{"rateLimit":{"id":"two","rate":1,"unit":"days"}}`},
		{"PUT", "one", "", `{"rateLimit":{"rate":1,"unit":"days","extra":true}}`},
		{"POST", "", "", `{"rateLimit":null}`},
		{"POST", "", "", `{"rateLimit":{"rate":1,"unit":"days"}}`},
	} {
		w := httptest.NewRecorder()
		vars := map[string]string{"project_id": "1"}
		if tc.pathName != "" {
			vars["name"] = tc.pathName
		}
		r := mux.SetURLVars(httptest.NewRequest(tc.method, "/limits"+tc.query, strings.NewReader(tc.body)), vars)
		service.ManageRateLimits(w, r)
		if w.Code != 400 {
			t.Fatalf("%+v: %d", tc, w.Code)
		}
	}
}

type createdLimitStore struct{ rateLimitStore }

func (*createdLimitStore) CreateRateLimit(context.Context, int, models.NamedRateLimit) error {
	return nil
}

func TestRateLimitCreatedLocation(t *testing.T) {
	for _, tc := range []struct{ scope, want string }{{"mock-apis", "/api/v1/mock-apis/42/settings/rateLimits/a%20b"}, {"projects", "/api/v1/projects/42/rate-limits/a%20b"}} {
		r := mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(`{"rateLimit":{"id":"a b","rate":1,"unit":"seconds"}}`)), map[string]string{"scope": tc.scope})
		w := httptest.NewRecorder()
		manageNamedRateLimit(w, r, &createdLimitStore{}, 42, "")
		if w.Code != 201 || w.Header().Get("Location") != tc.want || !strings.Contains(w.Body.String(), `"self":"`+tc.want+`"`) {
			t.Fatal(w.Code, w.Header(), w.Body)
		}
	}
}
