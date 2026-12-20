package postgresql

import (
	"context"
	"errors"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestWireDocumentsAtomicPublication(t *testing.T) {
	s := auditTestStorage(t, 110)
	ctx := context.Background()
	stub := models.RestStub{Name: "hello", Type: "text", Method: "GET", Path: "/hello", ResponseBody: "one", ResponseStatus: 200, ResponseSequence: "[]", QueryParams: "{}"}
	docs := models.WireDocuments{OpenAPI: &models.WireDocument{Data: []byte("first")}, GraphQL: &models.WireDocument{Data: []byte("type Query { one: String }")}}
	// A failed second document must also roll back the project and first document.
	docs.GraphQL.Revision = 123
	if _, _, err := s.CreateWireProjectWithDocuments(ctx, "combined", 0, []models.RestStub{stub}, docs); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	docs.GraphQL.Revision = 0
	id, rows, err := s.CreateWireProjectWithDocuments(ctx, "combined", 0, []models.RestStub{stub}, docs)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	if _, err = s.db.Exec("UPDATE project_openapi_contracts SET mode='soft',validate_responses=true,public_documentation=true,portal_oidc=true WHERE project_id=$1", id); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("UPDATE project_graphql_schemas SET federated=true,record_calls=true WHERE project_id=$1", id); err != nil {
		t.Fatal(err)
	}
	read := func(wantAPI, wantGraph, wantStub string) {
		t.Helper()
		a, err := s.OpenAPIContract(ctx, id, 0)
		if err != nil || a.Document != wantAPI || a.Mode != "soft" || !a.ValidateResponses || !a.PublicDocumentation || !a.PortalOIDC {
			t.Fatal(a, err)
		}
		g, err := s.GraphQLRuntime(ctx, id, 0)
		if err != nil || g.Document != wantGraph || !g.Federated || !g.Recording {
			t.Fatal(g, err)
		}
		var body string
		if err = s.db.Get(&body, "SELECT response_body FROM reststubs WHERE project_id=$1", id); err != nil || body != wantStub {
			t.Fatal(body, err)
		}
		docs.OpenAPI.Revision, docs.GraphQL.Revision = a.Revision, g.Revision
	}
	old := string(docs.GraphQL.Data)
	read("first", old, "one")
	docs.OpenAPI.Data = []byte("second")
	docs.GraphQL.Data = []byte("type Query { two: String }")
	stub.ResponseBody = "two"
	replace := func(input ...models.RestStub) error {
		_, err := s.ReplaceWireMappingsWithDocuments(ctx, id, input, func([]models.RestStub) error { return nil }, docs)
		return err
	}
	docs.GraphQL.Revision++
	if err = replace(stub); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	read("first", old, "one")
	// A deferred mapping conflict must roll back both documents as well.
	duplicate := stub
	duplicate.Name = "another"
	if err = replace(stub, duplicate); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	read("first", old, "one")
	if err = replace(stub); err != nil {
		t.Fatal(err)
	}
	read("second", string(docs.GraphQL.Data), "two")
}
