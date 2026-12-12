package rest

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"

	"SuperStub/internal/domain/models"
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
