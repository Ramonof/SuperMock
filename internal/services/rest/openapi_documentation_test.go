package rest

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type publishedContractStore struct {
	widgetStore
	published bool
}

func (s *publishedContractStore) OpenAPIContract(ctx context.Context, project int, known int64) (models.OpenAPIContract, error) {
	c, err := s.widgetStore.OpenAPIContract(ctx, project, known)
	c.PublicDocumentation = s.published
	return c, err
}

func TestPublicDocumentationIsOptInAndEscapesExamples(t *testing.T) {
	store := &publishedContractStore{widgetStore: widgetStore{doc: widgetContract, revision: 1}}
	store.doc = strings.Replace(store.doc, "'201': {description: Created}", `'201':
          description: Created
          x-internal-key: hidden-marker
          content:
            text/plain:
              examples:
                first: {value: "<script>alert(1)</script>"}
            application/json:
              example: false`, 1)
	service := New(nil, store, store, store, store)
	call := func(project, method string) *httptest.ResponseRecorder {
		r := mux.SetURLVars(httptest.NewRequest(method, "/", nil), map[string]string{"project_id": project})
		w := httptest.NewRecorder()
		service.ServeOpenAPIDocumentation(w, r, nil)
		return w
	}
	if w := call("1", "GET"); w.Code != 404 || strings.Contains(w.Body.String(), "Inventory") {
		t.Fatal(w)
	}
	store.published = true
	w := call("1", "GET")
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatal(w)
	}
	for _, part := range []string{"Inventory", "POST", "/widgets/{id}", "X-Client", "limit", "Widget", "name", "201", "Created", "&lt;script&gt;", "<pre>false</pre>"} {
		if !strings.Contains(w.Body.String(), part) {
			t.Error("missing", part)
		}
	}
	for _, part := range []string{"<script>", "hidden-marker", "catalog.example.test"} {
		if strings.Contains(w.Body.String(), part) {
			t.Error("unexpected", part)
		}
	}
	if head := call("1", "HEAD"); head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("Content-Length") != w.Header().Get("Content-Length") {
		t.Fatal(head)
	}
	if call("2", "GET").Code != 404 || call("abc", "GET").Code != 404 {
		t.Fatal("wrong project")
	}
	store.published = false
	if call("1", "GET").Code != 404 {
		t.Fatal("publication not revoked")
	}
}
