package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestPriorityPrecedesSpecificityForMatchingRoutes(t *testing.T) {
	general := models.RestStub{ID: 2, Method: "ANY", Path: "/users/{id}", Type: "text", ResponseBody: "general"}
	specific := models.RestStub{ID: 1, Method: "GET", Path: "/users/42", QueryParams: `{"q":"yes"}`, Type: "text", ResponseBody: "specific"}
	for _, tc := range []struct {
		priority  int32
		url, want string
	}{
		{1, "/projects/1/users/42?q=yes", "general"},
		{5, "/projects/1/users/42?q=yes", "specific"},
		{10, "/projects/1/users/42?q=yes", "specific"},
		{10, "/projects/1/users/42", "general"},
	} {
		general.Priority = &tc.priority
		for _, order := range [][]models.RestStub{{general, specific}, {specific, general}} {
			out := httptest.NewRecorder()
			newTestService(&testStore{stubs: order}).ServeStub(out, httptest.NewRequest("GET", tc.url, nil))
			if out.Code != 200 || out.Body.String() != tc.want {
				t.Fatalf("priority %d, %s: got %d %q, want %q", tc.priority, tc.url, out.Code, out.Body.String(), tc.want)
			}
		}
	}
}

func TestPriorityMappingImportValidatesBeforeBatchWrite(t *testing.T) {
	mapping := func(priority string) string {
		return "{" + priority + `"request":{"urlPath":"/work"},"response":{"body":"ok"}}`
	}
	for _, tc := range []struct {
		priority string
		code     int
	}{
		{`"priority":1,`, 200}, {`"priority":5,`, 409}, {`"priority":0,`, 400}, {`"priority":-1,`, 400}, {`"priority":2147483648,`, 400},
	} {
		store := &testStore{}
		doc := `{"mappings":[` + mapping("") + "," + mapping(tc.priority) + "]}"
		req := mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(doc)), map[string]string{"project_id": "1"})
		out := httptest.NewRecorder()
		newTestService(store).ImportWireMock(out, req)
		if out.Code != tc.code || (tc.code == 200) != (store.batchCalls == 1) {
			t.Fatalf("%s: status=%d writes=%d body=%s", tc.priority, out.Code, store.batchCalls, out.Body)
		}
	}
}
