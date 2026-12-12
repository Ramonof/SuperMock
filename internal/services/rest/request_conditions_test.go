package rest

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

func TestConditionedRoutesRoundTripAndWinMatchingTies(t *testing.T) {
	vars := map[string]string{"project_id": "1"}
	doc := `{"mappings":[
	  {"request":{"urlPath":"/same","method":"GET"},"response":{"body":"normal"}},
	  {"request":{"urlPath":"/same","method":"GET","headers":{"x-mode":{"contains":"lab"}},"cookies":{"tier":{"equalTo":"gold"}}},"response":{"body":"special"}}
	]}`
	store := &testStore{}
	service := newTestService(store)
	out := httptest.NewRecorder()
	service.ImportWireMock(out, mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(doc)), vars))
	if out.Code != 200 || len(store.saved) != 2 {
		t.Fatalf("import: %d %s", out.Code, out.Body)
	}
	store.stubs = store.saved
	for _, useOpenAPI := range []bool{false, true} {
		export := httptest.NewRecorder()
		r := mux.SetURLVars(httptest.NewRequest("GET", "/", nil), vars)
		copyStore := &testStore{}
		copyService := newTestService(copyStore)
		load := httptest.NewRecorder()
		if useOpenAPI {
			service.ExportOpenAPI(export, r)
		} else {
			service.ExportWireMock(export, r)
		}
		if export.Code != 200 {
			t.Fatalf("export: %s", export.Body)
		}
		importReq := mux.SetURLVars(httptest.NewRequest("POST", "/", bytes.NewReader(export.Body.Bytes())), vars)
		if useOpenAPI {
			copyService.ImportOpenAPI(load, importReq)
		} else {
			copyService.ImportWireMock(load, importReq)
		}
		if load.Code != 200 || len(copyStore.saved) != 2 {
			t.Fatalf("reimport: %d %s", load.Code, load.Body)
		}
		copyStore.stubs = copyStore.saved
		for _, tc := range []struct{ header, cookie, want string }{{"lab1", "gold", "special"}, {"lab1", "silver", "normal"}, {"prod", "gold", "normal"}} {
			request := httptest.NewRequest("GET", "/projects/1/same", nil)
			request.Header.Set("X-Mode", tc.header)
			request.Header.Set("Cookie", "tier="+tc.cookie)
			result := httptest.NewRecorder()
			copyService.ServeStub(result, request)
			if result.Code != 200 || result.Body.String() != tc.want {
				t.Fatalf("openapi=%v header=%s cookie=%s: %q", useOpenAPI, tc.header, tc.cookie, result.Body)
			}
		}
	}
	// Header names compare without regard to case when importing a batch.
	dup := strings.Replace(doc, `{"request":{"urlPath":"/same","method":"GET"}`, `{"name":"distinct name","request":{"urlPath":"/same","method":"GET","headers":{"X-Mode":{"contains":"lab"}},"cookies":{"tier":{"equalTo":"gold"}}}`, 1)
	invalid := httptest.NewRecorder()
	empty := &testStore{}
	newTestService(empty).ImportWireMock(invalid, mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(dup)), vars))
	if invalid.Code != 409 || empty.batchCalls != 0 {
		t.Fatalf("duplicate accepted: %d, writes=%d", invalid.Code, empty.batchCalls)
	}
}
