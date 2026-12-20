package rest

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestWireMockRoundTrip(t *testing.T) {
	stubs := []models.RestStub{
		{ID: 2, Name: "image", Method: "ANY", Path: "/png", Type: "base64", ResponseBody: "AQI=", ResponseStatus: 201, ResponseDelayMs: 17},
		{ID: 1, Name: "find", Method: "GET", Path: "/users/{id}", Type: "json", ResponseBody: `{"ok":true}`, QueryParams: `{"view":"short"}`, ResponseHeaders: `{"X-Test":"yes"}`, ResponseStatus: 200},
	}
	vars := map[string]string{"project_id": "7"}
	out := httptest.NewRecorder()
	newTestService(&testStore{stubs: stubs}).ExportWireMock(out, mux.SetURLVars(httptest.NewRequest("GET", "/", nil), vars))
	var bundle wireBundle
	if err := json.Unmarshal(out.Body.Bytes(), &bundle); err != nil || len(bundle.Mappings) != 2 {
		t.Fatal(err, out.Body.String())
	}
	m := bundle.Mappings[0]
	if m.Request.Template != "/users/{id}" || *m.Request.Query["view"].EqualTo != "short" || m.Response.Headers.first("Content-Type") != "application/json" {
		t.Fatal(m)
	}
	store := &testStore{}
	w := httptest.NewRecorder()
	newTestService(store).ImportWireMock(w, mux.SetURLVars(httptest.NewRequest("POST", "/", bytes.NewReader(out.Body.Bytes())), vars))
	if w.Code != 200 || store.batchCalls != 1 || len(store.saved) != 2 {
		t.Fatal(w.Code, w.Body.String())
	}
	image := store.saved[1]
	if image.ProjectId != 7 || image.Type != "base64" || image.Method != "ANY" || image.ResponseBody != "AQI=" || image.ResponseDelayMs != 17 || image.ResponseStatus != 201 {
		t.Fatal(image)
	}
}
func TestWireMockUnsupportedBehaviorDoesNotPartiallyImport(t *testing.T) {
	good := `{"request":{"urlPath":"/test"},"response":{"body":"hello"}}`
	for _, tc := range []struct {
		archive string
		status  int
	}{
		{good, 200},
		{`{"mappings":[` + good + `,{"request":{"urlPath":"/other","bodyPatterns":[{"matchesXPath":"//entry["}]},"response":{}}]}`, 400},
		{`{"mappings":[` + good + `,` + good + `]}`, 409},
		{`{"request":{"urlPath":"/test"},"response":{"bodyFileName":"external.txt"}}`, 400},
	} {
		store := &testStore{}
		w := httptest.NewRecorder()
		newTestService(store).ImportWireMock(w, mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(tc.archive)), map[string]string{"project_id": "1"}))
		if w.Code != tc.status || ((store.batchCalls == 1) != (tc.status == 200)) {
			t.Fatal(w.Code, w.Body.String(), store.batchCalls)
		}
	}
}
func TestWireMockExportRefusesSequence(t *testing.T) {
	stub := models.RestStub{Name: "steps", Method: "GET", Path: "/sequence", Type: "text", ResponseSequence: `[{}]`}
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ExportWireMock(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 422 || !strings.Contains(w.Body.String(), "steps") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestWireMockTemporaryMappingChangesETag(t *testing.T) {
	row := models.RestStub{ID: 7, Name: "stock", Path: "/stock", Method: "GET", Type: "text", ResponseBody: "ok"}
	durable, tag, err := wireSnapshot([]models.RestStub{row})
	if err != nil || bytes.Contains(durable, []byte("persistent")) {
		t.Fatal(string(durable), err)
	}
	row.MappingTemporary = true
	temporary, changed, err := wireSnapshot([]models.RestStub{row})
	if err != nil || tag == changed || !bytes.Contains(temporary, []byte(`"persistent":false`)) {
		t.Fatal(string(temporary), err)
	}
}
