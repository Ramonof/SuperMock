package rest

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestTraceStubSelectionAndRequestLog(t *testing.T) {
	trace := models.RestStub{ID: 3, ProjectId: 7, Name: "trace", Method: "TRACE", Path: "/echo", Type: "template", ResponseBody: `{{request.method}}|{{request.headers.Authorization}}`, ResponseStatus: 200}
	if err := validateRestStub(trace); err != nil {
		t.Fatal(err)
	}
	fallback := trace
	fallback.ID, fallback.Method, fallback.Name, fallback.ResponseBody = 4, "ANY", "fallback", "fallback"
	store := &testStore{stubs: []models.RestStub{fallback, trace}}
	service := newTestService(store)
	got := callHTTPTester(t, service, `{"method":"TRACE","path":"/echo"}`, 200)
	if got.Status != 200 || got.Body != "TRACE|" {
		t.Fatal(got)
	}
	if len(store.logs) != 1 || store.logs[0].Method != "TRACE" || store.logs[0].StubID == nil || *store.logs[0].StubID != 3 {
		t.Fatal(store.logs)
	}
	for _, method := range []string{"ANY", "CONNECT", "trace", "TRACE "} {
		callHTTPTester(t, service, `{"method":"`+method+`","path":"/echo"}`, 400)
	}
	if len(store.logs) != 1 || validHTTPMethod("TRACE") {
		t.Fatal("invalid requests reached the mock or outbound method policy changed")
	}
	w := httptest.NewRecorder()
	service.ServeStub(w, httptest.NewRequest("GET", "/projects/7/echo", nil))
	if w.Body.String() != "fallback" {
		t.Fatal(w.Body)
	}
}

func TestTraceOpenAPIGenerationAndWireRoundTrip(t *testing.T) {
	const spec = `openapi: 3.0.3
info: {title: Methods, version: "1"}
paths:
  /diagnostics:
    trace:
      operationId: inspectRoute
      responses:
        '200':
          description: Result
          content:
            application/json:
              example: {ok: true}
`
	if _, err := compileContract(context.Background(), spec, false); err != nil {
		t.Fatal(err)
	}
	for _, generate := range []bool{false, true} {
		stubs, err := compileOpenAPIStubs([]byte(spec), 7, false, generate)
		if err != nil || len(stubs) != 1 || stubs[0].Method != "TRACE" || stubs[0].Path != "/diagnostics" {
			t.Fatal(stubs, err)
		}
		if generate && stubs[0].OpenAPISourceKey == nil {
			t.Fatal("missing generation key")
		}
		if !generate {
			testMethodRoundTrip(t, stubs[0], "trace")
		}
	}
}

func testMethodRoundTrip(t *testing.T, stub models.RestStub, operation string) {
	t.Helper()
	stub.ID = 1
	service := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for _, kind := range []string{"wiremock", "openapi"} {
		target := &testStore{}
		dest := newTestService(target)
		export, importDoc := service.ExportWireMock, dest.ImportWireMock
		if kind == "openapi" {
			export, importDoc = service.ExportOpenAPI, dest.ImportOpenAPI
		}
		call := func(handler http.HandlerFunc, method string, data []byte) *httptest.ResponseRecorder {
			t.Helper()
			req := mux.SetURLVars(httptest.NewRequest(method, "/", bytes.NewReader(data)), map[string]string{"project_id": "7"})
			w := httptest.NewRecorder()
			handler(w, req)
			if w.Code != 200 {
				t.Fatalf("%s %s: %d %s", kind, method, w.Code, w.Body)
			}
			return w
		}
		out := call(export, "GET", nil)
		if kind == "openapi" && !strings.Contains(out.Body.String(), `"`+operation+`":`) {
			t.Fatal(out.Body)
		}
		call(importDoc, "POST", out.Body.Bytes())
		if len(target.saved) != 1 || target.saved[0].Method != stub.Method || target.saved[0].Path != stub.Path {
			t.Fatal(kind, target.saved)
		}
		target.stubs = target.saved
		w := httptest.NewRecorder()
		dest.ServeStub(w, httptest.NewRequest(stub.Method, "/projects/7"+stub.Path, nil))
		if w.Code != stub.ResponseStatus || w.Body.String() != stub.ResponseBody {
			t.Fatalf("%s returned %d %s", kind, w.Code, w.Body)
		}
	}
}
