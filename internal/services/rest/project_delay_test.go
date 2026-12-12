package rest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type delayStore struct {
	testStore
	settings map[int]models.DelayDistribution
	readErr  error
}

func (s *delayStore) ProjectDelay(_ context.Context, project int) (models.DelayDistribution, error) {
	if d, ok := s.settings[project]; ok {
		return d, s.readErr
	}
	return models.DelayDistribution{Type: "none"}, s.readErr
}

func (s *delayStore) PutProjectDelay(_ context.Context, project int, d models.DelayDistribution) error {
	s.settings[project] = d
	return nil
}

func TestManageProjectDelay(t *testing.T) {
	store := &delayStore{settings: map[int]models.DelayDistribution{}}
	service := New(nil, store, store, store, store)
	call := func(method, project, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := mux.SetURLVars(httptest.NewRequest(method, "/", strings.NewReader(body)), map[string]string{"project_id": project})
		service.ManageProjectDelay(w, r)
		return w
	}
	for _, raw := range []string{`{"type":"uniform","lower":3,"upper":5}`, `{"type":"lognormal","median":10,"sigma":0.5,"maxValue":150}`, `{"type":"fixed","milliseconds":30}`, `{"type":"none"}`} {
		body := `{"delayDistribution":` + raw + `}`
		w := call("PUT", "1", body)
		if w.Code != 200 || call("GET", "1", "").Body.String() != w.Body.String() {
			t.Fatal(raw, w.Code, w.Body.String())
		}
		var got map[string]map[string]any
		var want map[string]map[string]any
		if json.Unmarshal(w.Body.Bytes(), &got) != nil || json.Unmarshal([]byte(body), &want) != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(got, want)
		}
	}
	call("PUT", "1", `{"delayDistribution":{"type":"fixed","milliseconds":50}}`)
	for _, bad := range []string{`null`, `{}`, `{"delayDistribution":null}`, `{"delayDistribution":{"type":"fixed"}}`, `{"delayDistribution":{"type":"none","milliseconds":0}}`, `{"delayDistribution":{"type":"fixed","milliseconds":60001}}`, `{"delayDistribution":{"type":"uniform","milliseconds":1,"lower":1,"upper":2}}`, `{"delayDistribution":{"type":"none"}}{}`} {
		if w := call("PUT", "1", bad); w.Code != 400 {
			t.Fatal(bad, w.Code)
		}
	}
	if w := call("GET", "1", ""); !strings.Contains(w.Body.String(), `"milliseconds":50`) {
		t.Fatal(w.Body.String())
	}
	if w := call("GET", "2", ""); !strings.Contains(w.Body.String(), `"type":"none"`) {
		t.Fatal(w.Body.String())
	}
}

func TestProjectDelayAppliedAfterSelectingStep(t *testing.T) {
	var project models.DelayDistribution
	if err := json.Unmarshal([]byte(`{"type":"uniform","lower":40,"upper":40}`), &project); err != nil {
		t.Fatal(err)
	}
	stub := models.RestStub{ResponseDelayMs: 7}
	steps, err := models.ParseResponseSteps(`[{},{ "response_delay_ms":12},{"delay_distribution":{"type":"fixed","milliseconds":5}},{"delay_distribution":{"type":"none"}}]`)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{47, 52, 5, 0} {
		if got := steps[i].Apply(stub).EffectiveDelayMilliseconds(&project); got != want {
			t.Fatalf("step %d: got %d, want %d", i, got, want)
		}
	}
}

func TestProjectDelayRespectsClientDeadlineAndStubOverride(t *testing.T) {
	ms := 60000
	store := &delayStore{settings: map[int]models.DelayDistribution{1: {Type: "fixed", Milliseconds: &ms}}}
	store.stubs = []models.RestStub{{ID: 1, Name: "example", Method: "GET", Path: "/ok", Type: "text", ResponseBody: "ok"}}
	service := New(nil, store, store, store, store)
	request := func(project string, timeout time.Duration) *httptest.ResponseRecorder {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/"+project+"/ok", nil).WithContext(ctx))
		return w
	}
	if w := request("1", 15*time.Millisecond); w.Body.Len() != 0 || len(store.logs) != 0 {
		t.Fatal(w.Body, store.logs)
	}
	if w := request("2", time.Second); w.Body.String() != "ok" {
		t.Fatal(w.Body)
	}
	store.stubs[0].DelayDistribution = &models.DelayDistribution{Type: "none"}
	if w := request("1", time.Second); w.Body.String() != "ok" {
		t.Fatal(w.Body)
	}
	store.readErr = errors.New("settings unavailable")
	if w := request("1", time.Second); w.Code != 500 {
		t.Fatal(w.Code)
	}
}

type generatedDelayStore struct {
	*delayStore
	graphqlSchemaStore
}

func (*generatedDelayStore) GraphQLRuntime(context.Context, int, int64) (models.GraphQLRuntime, error) {
	return models.GraphQLRuntime{Revision: 1, Document: "type Query { hello: String }", Generation: "{}", Validation: "off"}, nil
}

func TestGeneratedGraphQLInheritsProjectDelay(t *testing.T) {
	ms := 20
	store := &generatedDelayStore{delayStore: &delayStore{settings: map[int]models.DelayDistribution{1: {Type: "fixed", Milliseconds: &ms}}}}
	service := New(nil, store, store, store, store)
	w := httptest.NewRecorder()
	start := time.Now()
	service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/graphql?query=%7Bhello%7D", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"hello"`) || time.Since(start) < 20*time.Millisecond {
		t.Fatal(w.Code, w.Body, time.Since(start))
	}
}
