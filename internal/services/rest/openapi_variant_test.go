package rest

import (
	"SuperStub/internal/domain/models"
	"bytes"
	"encoding/json"
	"github.com/gorilla/mux"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestOpenAPIVariantRoundTrip(t *testing.T) {
	base := models.RestStub{ID: 50, ProjectId: 6, Name: "ordinary", Method: "GET", Path: "/items", Type: "json", ResponseBody: "{}", ResponseHeaders: "{}", QueryParams: "{}", ResponseSequence: "[]", ResponseStatus: 200}
	special := base
	special.ID, special.Name, special.QueryParams, special.ResponseDelayMs = 51, "filtered", `{"view":"short"}`, 30
	special.ResponseSequence = `[{"response_status":503}]`
	priority := int32(2)
	special.Priority = &priority
	fallback := base
	fallback.ID, fallback.Method, fallback.Name = 52, "ANY", "fallback"
	global := fallback
	global.ID, global.Path, global.Name = 53, "*", "project fallback"
	input := &testStore{stubs: []models.RestStub{special, fallback, base, global}}
	exported := httptest.NewRecorder()
	newTestService(input).ExportOpenAPI(exported, mux.SetURLVars(httptest.NewRequest("GET", "/", nil), map[string]string{"project_id": "6"}))
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
		}
	}
	if err := json.Unmarshal(exported.Body.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	if spec.Paths["/items"]["get"].OperationID != "ordinary" {
		t.Fatal("generic response missing from standard GET operation")
	}
	if _, invalid := spec.Paths["*"]; invalid || spec.Paths["x-supermock-any-url"]["x-supermock-any"].OperationID != global.Name {
		t.Fatal("missing any-URL extension", exported.Body.String())
	}
	store := &testStore{}
	imported := httptest.NewRecorder()
	newTestService(store).ImportOpenAPI(imported, mux.SetURLVars(httptest.NewRequest("POST", "/", bytes.NewReader(exported.Body.Bytes())), map[string]string{"project_id": "7"}))
	if imported.Code != 200 || store.batchCalls != 1 || len(store.saved) != 4 {
		t.Fatal(imported.Code, imported.Body.String(), store.saved)
	}
	want := map[string]models.RestStub{}
	for _, s := range input.stubs {
		s.ProjectId = 7
		s.ID = 0
		want[s.Name] = s
	}
	for _, s := range store.saved {
		if !reflect.DeepEqual(s, want[s.Name]) {
			t.Fatalf("unexpected imported variant: %+v", s)
		}
		delete(want, s.Name)
	}
}

func TestOpenAPIFileTemplateIsNotAnExample(t *testing.T) {
	stub := models.RestStub{ProjectId: 6, Name: "page", Method: "GET", Path: "/page", Type: fileTemplateType, ResponseStatus: 201, ResponseHeaders: `{"X-Lang":"{{request.query.lang}}"}`, ResponseBody: `{"bodyFileName":"pages/{{request.query.lang}}.txt","files":{"pages/en.txt":"SGVsbG8="}}`, ResponseSequence: "[]", QueryParams: "{}"}
	vars := map[string]string{"project_id": "6"}
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ExportOpenAPI(w, mux.SetURLVars(httptest.NewRequest("GET", "/", nil), vars))
	var spec struct {
		Paths map[string]map[string]struct{ Responses map[string]json.RawMessage }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	response := spec.Paths["/page"]["get"].Responses["201"]
	if !bytes.Contains(response, []byte("X-Lang")) || bytes.Contains(response, []byte("content")) || bytes.Contains(response, []byte("SGVsbG8=")) {
		t.Fatal(string(response))
	}
	store := &testStore{}
	imported := httptest.NewRecorder()
	newTestService(store).ImportOpenAPI(imported, mux.SetURLVars(httptest.NewRequest("POST", "/", bytes.NewReader(w.Body.Bytes())), vars))
	if imported.Code != 200 || len(store.saved) != 1 || store.saved[0].ResponseBody != stub.ResponseBody || store.saved[0].Type != fileTemplateType {
		t.Fatal(imported.Code, imported.Body, store.saved)
	}
}
