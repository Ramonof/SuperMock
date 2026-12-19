package rest

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type documentWireStore struct {
	versionedWireStore
	docs models.WireDocuments
}

func (s *documentWireStore) OpenAPIContract(context.Context, int, int64) (models.OpenAPIContract, error) {
	return models.OpenAPIContract{Document: "previous", Revision: 18, ValidateResponses: true}, nil
}
func (s *documentWireStore) GraphQLSchema(context.Context, int) (models.GraphQLRuntime, error) {
	return models.GraphQLRuntime{}, sql.ErrNoRows
}
func (s *documentWireStore) ReplaceWireMappingsWithDocuments(ctx context.Context, id int, stubs []models.RestStub, check func([]models.RestStub) error, docs models.WireDocuments) ([]models.RestStub, error) {
	saved, err := s.ReplaceWireMappings(ctx, id, stubs, check)
	if err == nil {
		s.docs = docs
	}
	return saved, err
}

func TestWireDocumentsCheckAndCompileBeforeReplacement(t *testing.T) {
	store := &documentWireStore{}
	svc := New(nil, store, store, store, store)
	_, etag, err := wireSnapshot(nil)
	if err != nil {
		t.Fatal(err)
	}
	const api = "openapi: 3.0.3\ninfo: {title: Test, version: '1'}\npaths: {}\n"
	const schema = "type Query { greeting: String }"
	put := func(openapi, graph, base string, want int) {
		t.Helper()
		data, err := json.Marshal(map[string]any{"mappings": []any{}, "documents": models.WireDocuments{
			OpenAPI: &models.WireDocument{Data: []byte(openapi), IfMatch: models.WireDocumentTag([]byte(base))},
			GraphQL: &models.WireDocument{Data: []byte(graph)},
		}})
		if err != nil {
			t.Fatal(err)
		}
		req := mux.SetURLVars(httptest.NewRequest("PUT", "/", bytes.NewReader(data)), map[string]string{"project_id": "1"})
		req.Header.Set("If-Match", etag)
		w := httptest.NewRecorder()
		svc.ReplaceWireMock(w, req)
		if w.Code != want {
			t.Fatalf("status %d, want %d: %s", w.Code, want, w.Body.String())
		}
	}
	put(api, schema, "stale", 412)
	put("not OpenAPI", schema, "previous", 400)
	put(api, "type Query {", "previous", 400)
	put(api, "", "previous", 400)
	put(api, string(make([]byte, 2<<20+1)), "previous", 413)
	if store.writes != 0 {
		t.Fatal("invalid project was saved")
	}
	put(api, schema, "previous", 204)
	if store.writes != 1 || store.docs.OpenAPI.Revision != 18 || store.docs.GraphQL.Revision != 0 || string(store.docs.GraphQL.Data) != schema {
		t.Fatal(store.docs)
	}
}
