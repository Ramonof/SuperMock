package rest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	storageerrors "SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type testStore struct {
	stubs       []models.RestStub
	saved       []models.RestStub
	logs        []models.RestRequestLog
	createErr   error
	batchErr    error
	deleteErr   error
	deleteRows  int64
	sequencePos int
	batchCalls  int
}

func (s *testStore) SaveStub(_ context.Context, stub models.RestStub) (models.RestStub, error) {
	if s.createErr != nil {
		return models.RestStub{}, s.createErr
	}
	stub.ID = len(s.saved) + 1
	s.saved = append(s.saved, stub)
	return stub, nil
}

func (s *testStore) SaveStubs(_ context.Context, stubs []models.RestStub) error {
	s.batchCalls++
	if s.batchErr != nil {
		return s.batchErr
	}
	s.saved = append(s.saved, stubs...)
	return nil
}

func (s *testStore) Stub(_ context.Context, _, _ string) (models.RestStub, error) {
	if len(s.stubs) == 0 {
		return models.RestStub{}, errors.New("stub not found")
	}
	return s.stubs[0], nil
}

func (s *testStore) Stubs(_ context.Context, _ string) ([]models.RestStub, error) {
	return s.stubs, nil
}
func (s *testStore) UpdateStub(_ context.Context, stub models.RestStub) (models.RestStub, error) {
	return stub, nil
}
func (s *testStore) DeleteStub(_ context.Context, _, _ string) (int64, error) {
	return s.deleteRows, s.deleteErr
}

func (s *testStore) RecordRestRequest(_ context.Context, entry models.RestRequestLog) error {
	s.logs = append(s.logs, entry)
	return nil
}

func (s *testStore) NextRestResponse(_ context.Context, stub models.RestStub) (models.RestStub, error) {
	var variants []models.RestStub
	if err := json.Unmarshal([]byte(stub.ResponseSequence), &variants); err != nil || len(variants) == 0 {
		return stub, err
	}
	variant := variants[s.sequencePos%len(variants)]
	s.sequencePos++
	variant.ID, variant.ProjectId, variant.Path, variant.Method = stub.ID, stub.ProjectId, stub.Path, stub.Method
	if variant.Type == "" {
		variant.Type = stub.Type
	}
	if variant.ResponseStatus == 0 {
		variant.ResponseStatus = stub.ResponseStatus
	}
	if variant.ResponseHeaders == "" {
		variant.ResponseHeaders = stub.ResponseHeaders
	}
	return variant, nil
}

func newTestService(store *testStore) *Rest { return New(nil, store, store, store, store) }

func TestValidateRestStub(t *testing.T) {
	valid := models.RestStub{Name: "get user", Path: "/users/{id}", Method: http.MethodGet, Type: "json", ResponseBody: `{"id":1}`, ResponseStatus: 200, ResponseHeaders: `{"X-Mock":"yes"}`, QueryParams: `{"active":"true"}`, ResponseSequence: "[]"}
	if err := validateRestStub(valid); err != nil {
		t.Fatalf("valid stub rejected: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*models.RestStub)
	}{
		{"missing name", func(s *models.RestStub) { s.Name = " " }},
		{"invalid status", func(s *models.RestStub) { s.ResponseStatus = 99 }},
		{"unsupported method", func(s *models.RestStub) { s.Method = "CONNECT" }},
		{"invalid JSON body", func(s *models.RestStub) { s.ResponseBody = "{" }},
		{"invalid headers", func(s *models.RestStub) { s.ResponseHeaders = `{"X-Bad":"a\r\nb"}` }},
		{"invalid query parameters", func(s *models.RestStub) { s.QueryParams = `[]` }},
		{"delay out of range", func(s *models.RestStub) { s.ResponseDelayMs = 60001 }},
		{"invalid base64", func(s *models.RestStub) { s.Type = "base64"; s.ResponseBody = "not-base64%" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := valid
			tc.mutate(&stub)
			if err := validateRestStub(stub); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestMatchesPathAndQuery(t *testing.T) {
	if !matchesPath("/users/{id}/posts/{post}", "/users/42/posts/3") {
		t.Fatal("expected path template to match")
	}
	if matchesPath("/users/{id}", "/users") {
		t.Fatal("expected path segment count mismatch")
	}
	if matchesPath("/users/{id}", "/users/") {
		t.Fatal("empty path parameter must not match")
	}
	if !matchesQuery(`{"page":"2"}`, map[string][]string{"page": {"2", "3"}}) {
		t.Fatal("expected configured query value to match")
	}
	if matchesQuery(`{"page":"2"}`, map[string][]string{"page": {"1"}}) {
		t.Fatal("unexpected query match")
	}
}

func TestServeStubPicksMostSpecificAndLogsMatch(t *testing.T) {
	store := &testStore{stubs: []models.RestStub{
		{ID: 1, ProjectId: 7, Name: "wildcard", Path: "/users/{id}", Method: "ANY", Type: "json", ResponseBody: `{"selected":"wildcard"}`, ResponseStatus: 200, ResponseHeaders: `{}`, QueryParams: `{}`},
		{ID: 2, ProjectId: 7, Name: "exact", Path: "/users/me", Method: http.MethodGet, Type: "json", ResponseBody: `{"selected":"exact"}`, ResponseStatus: 201, ResponseHeaders: `{"X-Stub":"exact"}`, QueryParams: `{"view":"full"}`},
	}}
	req := httptest.NewRequest(http.MethodGet, "/projects/7/users/me?view=full", nil)
	res := httptest.NewRecorder()
	newTestService(store).ServeStub(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusCreated)
	}
	if got := res.Header().Get("X-Stub"); got != "exact" {
		t.Fatalf("X-Stub = %q, want exact", got)
	}
	if got := strings.TrimSpace(res.Body.String()); got != `{"selected":"exact"}` {
		t.Fatalf("body = %s", got)
	}
	if len(store.logs) != 1 || !store.logs[0].Matched || store.logs[0].StubID == nil || *store.logs[0].StubID != 2 {
		t.Fatalf("unexpected request log: %#v", store.logs)
	}
}

func TestServeStubCyclesSequenceAndRecordsMiss(t *testing.T) {
	store := &testStore{stubs: []models.RestStub{{ID: 4, ProjectId: 7, Name: "sequence", Path: "/sequence", Method: http.MethodGet, Type: "json", ResponseBody: `{}`, ResponseStatus: 200, ResponseHeaders: `{}`, ResponseSequence: `[{"response_body":"{\"n\":1}","response_status":200},{"response_body":"{\"n\":2}","response_status":202}]`}}}
	service := newTestService(store)
	wantStatuses := []int{http.StatusOK, http.StatusAccepted, http.StatusOK}
	for i, want := range []string{`{"n":1}`, `{"n":2}`, `{"n":1}`} {
		res := httptest.NewRecorder()
		service.ServeStub(res, httptest.NewRequest(http.MethodGet, "/projects/7/sequence", nil))
		if got := strings.TrimSpace(res.Body.String()); got != want {
			t.Fatalf("response %d = %s, want %s", i, got, want)
		}
		if res.Code != wantStatuses[i] {
			t.Fatalf("response %d status = %d, want %d", i, res.Code, wantStatuses[i])
		}
	}
	miss := httptest.NewRecorder()
	service.ServeStub(miss, httptest.NewRequest(http.MethodGet, "/projects/7/not-found", nil))
	if miss.Code != http.StatusNotFound {
		t.Fatalf("miss status = %d, want 404", miss.Code)
	}
	if len(store.logs) != 4 || store.logs[3].Matched || store.logs[3].Status != http.StatusNotFound {
		t.Fatalf("miss not recorded: %#v", store.logs)
	}
}

func TestRejectRemovedScriptResponses(t *testing.T) {
	for _, kind := range []string{"goroovy", "javascript"} {
		t.Run(kind, func(t *testing.T) {
			service := newTestService(&testStore{})
			for _, tc := range []struct {
				name, method string
				handler      http.HandlerFunc
			}{
				{"create", http.MethodPost, service.CreateRestStub},
				{"update", http.MethodPut, service.UpdateRestStub},
			} {
				t.Run(tc.name, func(t *testing.T) {
					body := `{"name":"old","method":"GET","path":"/old","type":"` + kind + `","response_body":"return res1"}`
					req := httptest.NewRequest(tc.method, "/", strings.NewReader(body))
					req = mux.SetURLVars(req, map[string]string{"project_id": "7", "id": "3"})
					res := httptest.NewRecorder()
					tc.handler(res, req)
					if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "type") {
						t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
					}
				})
			}
			stub := models.RestStub{Name: "old", Method: "GET", Path: "/old", Type: "text", ResponseSequence: `[{"type":"` + kind + `","response_body":"return res1"}]`}
			if err := validateRestStub(stub); err == nil || !strings.Contains(err.Error(), "response_sequence") {
				t.Fatalf("invalid sequence error: %v", err)
			}
		})
	}
}

func TestUnsupportedStoredResponseIsNotExecuted(t *testing.T) {
	for _, kind := range []string{"goroovy", "javascript", "unknown"} {
		t.Run(kind, func(t *testing.T) {
			store := &testStore{stubs: []models.RestStub{{ID: 3, ProjectId: 7, Name: "old", Path: "/old", Method: http.MethodGet, Type: kind, ResponseBody: "return res1", ResponseStatus: 201}}}
			res := httptest.NewRecorder()
			newTestService(store).ServeStub(res, httptest.NewRequest(http.MethodGet, "/projects/7/old", nil))
			if res.Code != http.StatusInternalServerError || strings.TrimSpace(res.Body.String()) != "unsupported response type" {
				t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
			}
			if len(store.logs) != 1 || store.logs[0].Status != res.Code || !store.logs[0].Matched {
				t.Fatalf("unexpected journal: %#v", store.logs)
			}
		})
	}
}

func TestServeStubWritesTextAndBase64Responses(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte{0x00, 0x7f, 0xff})
	cases := []struct {
		name, responseType, responseBody, contentType string
		wantBody                                      []byte
	}{
		{"text", "text", "plain text", "text/plain; charset=utf-8", []byte("plain text")},
		{"base64", "base64", encoded, "application/octet-stream", []byte{0x00, 0x7f, 0xff}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &testStore{stubs: []models.RestStub{{ID: 5, ProjectId: 7, Name: tc.name, Path: "/payload", Method: http.MethodGet, Type: tc.responseType, ResponseBody: tc.responseBody, ResponseStatus: http.StatusAccepted, ResponseHeaders: `{}`}}}
			res := httptest.NewRecorder()
			newTestService(store).ServeStub(res, httptest.NewRequest(http.MethodGet, "/projects/7/payload", nil))
			if res.Code != http.StatusAccepted {
				t.Fatalf("status = %d, want %d", res.Code, http.StatusAccepted)
			}
			if got := res.Header().Get("Content-Type"); got != tc.contentType {
				t.Fatalf("Content-Type = %q, want %q", got, tc.contentType)
			}
			if got := res.Body.Bytes(); string(got) != string(tc.wantBody) {
				t.Fatalf("body = %v, want %v", got, tc.wantBody)
			}
		})
	}
}

func TestCreateStubValidationAndConflict(t *testing.T) {
	store := &testStore{}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/7/stub", strings.NewReader(`{"name":"ready","path":"users","method":"GET","type":"json","response_body":"{}"}`))
	res := httptest.NewRecorder()
	newTestService(store).CreateRestStub(res, mux.SetURLVars(req, map[string]string{"project_id": "7"}))
	if res.Code != http.StatusOK {
		t.Fatalf("create status = %d, body=%s", res.Code, res.Body.String())
	}
	var created models.RestStub
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID != 1 || created.Path != "/users" {
		t.Fatalf("unexpected created stub: %#v", created)
	}

	store.createErr = storageerrors.ErrConflict
	conflict := httptest.NewRecorder()
	newTestService(store).CreateRestStub(conflict, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"dupe","path":"/users","method":"GET","type":"json","response_body":"{}"}`)), map[string]string{"project_id": "7"}))
	if conflict.Code != http.StatusConflict {
		t.Fatalf("conflict status = %d, want 409", conflict.Code)
	}
}

func TestDeleteStubReportsDeletedAndMissingRows(t *testing.T) {
	cases := []struct {
		name       string
		deleteRows int64
		wantStatus int
	}{
		{"deleted", 1, http.StatusNoContent},
		{"missing", 0, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &testStore{deleteRows: tc.deleteRows}
			req := mux.SetURLVars(httptest.NewRequest(http.MethodDelete, "/api/v1/projects/7/stub/3", nil), map[string]string{"project_id": "7", "id": "3"})
			res := httptest.NewRecorder()
			newTestService(store).DeleteRestStub(res, req)
			if res.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", res.Code, tc.wantStatus, res.Body.String())
			}
		})
	}
}

func TestImportOpenAPIJSONYAMLAndRejectBeforeSave(t *testing.T) {
	cases := []struct{ name, body string }{
		{"json", `{"openapi":"3.0.3","paths":{"/items/{id}":{"get":{"operationId":"getItem","responses":{"200":{"content":{"application/json":{"example":{"id":1}}}}}}}}}`},
		{"yaml", "openapi: 3.0.3\npaths:\n  /items/{id}:\n    get:\n      operationId: getItem\n      responses:\n        '200':\n          content:\n            application/json:\n              example:\n                id: 1\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &testStore{}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/7/openapi", strings.NewReader(tc.body))
			res := httptest.NewRecorder()
			newTestService(store).ImportOpenAPI(res, mux.SetURLVars(req, map[string]string{"project_id": "7"}))
			if res.Code != http.StatusOK {
				t.Fatalf("import status=%d body=%s", res.Code, res.Body.String())
			}
			if store.batchCalls != 1 || len(store.saved) != 1 {
				t.Fatalf("expected one atomic save, calls=%d stubs=%d", store.batchCalls, len(store.saved))
			}
			if store.saved[0].Path != "/items/{id}" || store.saved[0].Method != http.MethodGet || store.saved[0].ResponseBody != `{"id":1}` {
				t.Fatalf("unexpected imported stub: %#v", store.saved[0])
			}
		})
	}

	store := &testStore{}
	bad := `{"openapi":"3.0.3","paths":{"/items":{"get":{"operationId":"bad","responses":{"200":{"content":{"application/json":{"example":{}}}}}},"post":{"operationId":"bad","responses":{"200":{}}}}}}`
	res := httptest.NewRecorder()
	newTestService(store).ImportOpenAPI(res, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(bad)), map[string]string{"project_id": "7"}))
	if res.Code != http.StatusBadRequest || store.batchCalls != 0 {
		t.Fatalf("invalid duplicate import must not save: status=%d calls=%d", res.Code, store.batchCalls)
	}
}
