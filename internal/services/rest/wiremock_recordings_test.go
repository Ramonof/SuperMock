package rest

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type captureStore struct {
	testStore
	calls int
}

func (s *captureStore) ApplyRecordedMappings(_ context.Context, project int, plan func([]models.RestStub) ([]models.RestStub, error)) (int, error) {
	s.calls++
	changes, err := plan(s.stubs)
	if err != nil {
		return 0, err
	}
	for _, row := range changes {
		if row.ProjectId != project {
			panic("wrong project")
		}
		if row.ID == 0 {
			row.ID = len(s.stubs) + 1
			s.stubs = append(s.stubs, row)
		} else {
			s.stubs[row.ID-1] = row
		}
	}
	return len(changes), nil
}

func TestRecordWireMockPolicies(t *testing.T) {
	store := &captureStore{}
	svc := New(nil, store, store, store, store)
	post := func(query, data string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/?duplicatePolicy="+query, strings.NewReader(data))
		svc.RecordWireMock(w, mux.SetURLVars(r, map[string]string{"project_id": "12"}))
		if w.Code != status {
			t.Fatalf("%s: got %d %s, want %d", query, w.Code, w.Body.String(), status)
		}
	}
	const first = `{"name":"a","priority":1,"request":{"method":"GET","urlPath":"/x"},"response":{"status":200,"body":"one"}}`
	const next = `{"name":"b","request":{"urlPath":"/x","method":"GET"},"response":{"status":201,"body":"two"}}`
	const batch = `{"mappings":[` + first + "," + next + "]}"
	for _, query := range []string{"", "other", "overwrite&duplicatePolicy=ignore", "create_scenarios", "create_scenarios&session=invalid"} {
		post(query, first, 400)
	}
	post("overwrite", `{"mappings":[`+first+`,{}]}`, 400)
	post("ignore", `{"mappings":[]}`, 400)
	post("overwrite", `{"scenarioName":"manual",`+next[1:], 400)
	if store.calls != 0 {
		t.Fatal("invalid recording reached storage")
	}
	post("ignore", batch, 200)
	if len(store.stubs) != 1 || store.stubs[0].ResponseBody != "one" {
		t.Fatal(store.stubs)
	}
	post("overwrite", next, 200)
	if s := store.stubs[0]; len(store.stubs) != 1 || s.ID != 1 || s.Name != "a" || s.ResponseBody != "two" || s.ResponseStatus != 201 || s.EffectivePriority() != 1 {
		t.Fatal(store.stubs)
	}
	store.stubs[0].Type = "template"
	post("overwrite", first, 409)
	store.stubs[0].Type = "text"
	post("create_new", batch, 200)
	if len(store.stubs) != 3 || store.stubs[0].EffectivePriority() != 3 || store.stubs[1].EffectivePriority() != 2 || store.stubs[2].EffectivePriority() != 1 || store.stubs[1].Name == "a" {
		t.Fatal(store.stubs)
	}
	post("overwrite", first, 409)
	if store.stubs[0].ResponseBody != "two" {
		t.Fatal("ambiguous overwrite")
	}
	store.stubs = nil
	const session = "create_scenarios&session=857ae0b4-1fb1-4018-86e5-db424e56ab2d"
	post(session, first, 200)
	post(session, next, 200)
	post(session+"1", first, 400)
	post("create_scenarios&session=857ae0b4-1fb1-4018-86e5-db424e56ab2e", first, 200)
	a, b, c := store.stubs[0].ScenarioRule(), store.stubs[1].ScenarioRule(), store.stubs[2].ScenarioRule()
	if a == nil || b == nil || c == nil || a.Name != b.Name || a.Required != "Started" || a.Next == "" || a.Next != b.Required || b.Next != "" || c.Name == a.Name || c.Required != "Started" {
		t.Fatal(a, b, c)
	}
}
