package rest

import (
	"net/http/httptest"
	"testing"
)

func TestContractResponsesWithoutContent(t *testing.T) {
	const doc = `openapi: 3.0.3
info: {title: Inventory, version: '1'}
paths:
  /accepted:
    post:
      responses:
        202:
          description: Queued
          headers: {X-Job: {required: true, schema: {type: string, enum: [queued]}}}
  /reset:
    get:
      responses:
        205: {description: Reset, content: {application/json: {schema: {type: object}}}}
  /archived:
    delete:
      responses:
        204: {description: Archived}
  /head:
    head:
      responses:
        200: {description: Metadata, content: {text/plain: {example: original}}}
`
	stubs, err := compileOpenAPIStubs([]byte(doc), 1, true, true)
	if err != nil || len(stubs) != 4 {
		t.Fatal(stubs, err)
	}
	for i := range stubs {
		stubs[i].ID = i + 1
	}
	store := &widgetStore{doc: doc, revision: 1, mode: "hard", validateResponses: true}
	store.stubs = stubs
	service := New(nil, store, store, store, store)
	for _, tc := range []struct {
		method, path, contentType, job string
		status                         int
	}{
		{"POST", "/accepted", "", "queued", 202}, {"GET", "/reset", "application/json", "", 205},
		{"DELETE", "/archived", "", "", 204}, {"HEAD", "/head", "text/plain", "", 200},
	} {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest(tc.method, "/projects/1"+tc.path, nil))
		if w.Code != tc.status || w.Body.Len() != 0 || w.Header().Get("Content-Type") != tc.contentType || w.Header().Get("X-Job") != tc.job {
			t.Fatalf("%+v: %d, %q, %v", tc, w.Code, w.Body, w.Header())
		}
	}
}
