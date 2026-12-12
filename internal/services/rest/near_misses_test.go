package rest

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestUnmatchedRequestReportsRankedStubsWithoutChangingResponse(t *testing.T) {
	var conditions models.RequestConditions
	if err := json.Unmarshal([]byte(`{"bodyPatterns":[{"equalToJson":{"id":1}}]}`), &conditions); err != nil {
		t.Fatal(err)
	}
	store := &testStore{stubs: []models.RestStub{
		{ID: 8, Path: "/inventory", Method: "POST"},
		{ID: 5, Path: "/orders", Method: "GET"},
		{ID: 2, Path: "/orders", Method: "POST", Type: "text", RequestConditions: &conditions},
		{ID: 3, Path: "/ordres", Method: "POST"},
	}}
	w := httptest.NewRecorder()
	newTestService(store).ServeStub(w, httptest.NewRequest("POST", "/projects/1/orders", strings.NewReader(`{"id":2}`)))
	if w.Code != 404 || len(store.logs) != 1 || store.logs[0].Matched {
		t.Fatal(w.Code, store.logs)
	}
	misses := store.logs[0].NearMisses
	if len(misses) != 3 || misses[0].StubID != 2 || misses[1].StubID != 5 || misses[2].StubID != 3 {
		t.Fatal(misses)
	}
	for i, field := range []string{"request body", "method", "path"} {
		if !reflect.DeepEqual(misses[i].Differences, []string{field}) {
			t.Fatal(misses)
		}
	}
	w = httptest.NewRecorder()
	newTestService(store).ServeStub(w, httptest.NewRequest("POST", "/projects/1/orders", strings.NewReader(`{"id":1}`)))
	if len(store.logs) != 2 || !store.logs[1].Matched || len(store.logs[1].NearMisses) != 0 {
		t.Fatal(store.logs)
	}
}

func TestNearMissesReportFieldNamesWithoutRequestValues(t *testing.T) {
	var conditions models.RequestConditions
	if err := json.Unmarshal([]byte(`{"headers":{"Authorization":{"equalTo":"expected"}},"cookies":{"session":{"equalTo":"configured"}},"url":{"equalTo":"/orders?q=abc"}}`), &conditions); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/projects/7/orders?q=private", nil)
	r.Header.Set("Authorization", "secret")
	r.Header.Set("Cookie", "session=token")
	target := projectRequestTarget(r.URL, "7")
	misses := nearestStubs(r, "/orders", target, []models.RestStub{{ID: 2, Path: "*", Method: "ANY", QueryParams: `{"q":"active"}`, RequestConditions: &conditions}}, nil, nil, nil)
	if len(misses) != 1 || !reflect.DeepEqual(misses[0].Differences, []string{"URL", "cookie session", "header Authorization", "query q"}) {
		t.Fatal(misses)
	}
	b, err := json.Marshal(misses)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"expected", "configured", "private", "secret", "token", "active", "abc"} {
		if strings.Contains(string(b), value) {
			t.Fatal("included a request or matcher value")
		}
	}
}

type unavailableScenario struct {
	*testStore
	calls int
}

func (s *unavailableScenario) SelectRestScenario(context.Context, int, []models.RestStub, bool) (models.RestStub, bool, error) {
	s.calls++
	return models.RestStub{}, false, nil
}

func TestNearMissScenarioDiagnosticsDoNotRerunSelectionOrReadBody(t *testing.T) {
	var conditions models.RequestConditions
	if err := json.Unmarshal([]byte(`{"scenario":{"name":"Cart","requiredState":"Full"},"bodyPatterns":[{"contains":"marker"}]}`), &conditions); err != nil {
		t.Fatal(err)
	}
	store := &unavailableScenario{testStore: &testStore{stubs: []models.RestStub{{ID: 10, Path: "/cart", Method: "POST", RequestConditions: &conditions}}}}
	w := httptest.NewRecorder()
	reader := strings.NewReader(strings.Repeat("x", 1<<20+1))
	New(nil, store, store, store, store).ServeStub(w, httptest.NewRequest("POST", "/projects/1/cart", reader))
	if w.Code != 404 || store.calls != 1 || int64(reader.Len()) != reader.Size() || len(store.logs) != 1 {
		t.Fatal(w.Code, store.calls, reader.Len(), store.logs)
	}
	if got := store.logs[0].NearMisses; len(got) != 1 || !reflect.DeepEqual(got[0].Differences, []string{"scenario state"}) {
		t.Fatal(got)
	}
}
