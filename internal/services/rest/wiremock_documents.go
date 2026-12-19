package rest

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/graphql"
)

type wireDocumentReader interface {
	OpenAPIContract(context.Context, int, int64) (models.OpenAPIContract, error)
	GraphQLSchema(context.Context, int) (models.GraphQLRuntime, error)
}

// Verify the exact content pulled by the client, then pin the settings
// revision used to compile the incoming document until the transaction.
func (s *Rest) validateWireDocuments(w http.ResponseWriter, r *http.Request, project int, docs *models.WireDocuments) bool {
	if docs == nil {
		return true
	}
	if docs.OpenAPI == nil && docs.GraphQL == nil {
		if docs.GRPC != nil {
			return true
		}
		http.Error(w, "expected an OpenAPI or GraphQL document", 400)
		return false
	}
	store, ok := s.stubProvider.(wireDocumentReader)
	if project != 0 && !ok {
		http.Error(w, "document storage unavailable", 500)
		return false
	}
	ctx := r.Context()
	check := func(doc *models.WireDocument, current string, revision int64, err error) bool {
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "could not read project document", 500)
			return false
		}
		if len(doc.Data) > 2<<20 {
			http.Error(w, "document exceeds 2 MiB", 413)
			return false
		}
		if len(doc.Data) == 0 || !utf8.Valid(doc.Data) {
			http.Error(w, "expected a nonempty UTF-8 document", 400)
			return false
		}
		expected := ""
		if revision != 0 {
			expected = models.WireDocumentTag([]byte(current))
		}
		if doc.IfMatch != expected {
			http.Error(w, "project document changed; pull again before replacing", 412)
			return false
		}
		doc.Revision = revision
		return true
	}
	if doc := docs.OpenAPI; doc != nil {
		var contract models.OpenAPIContract
		var err error
		if project != 0 {
			contract, err = store.OpenAPIContract(ctx, project, 0)
		}
		if !check(doc, contract.Document, contract.Revision, err) {
			return false
		}
		if _, err = compileContract(ctx, string(doc.Data), contract.ValidateResponses); err != nil {
			http.Error(w, "invalid OpenAPI document: "+err.Error(), 400)
			return false
		}
	}
	if doc := docs.GraphQL; doc != nil {
		var schema models.GraphQLRuntime
		var err error
		if project != 0 {
			schema, err = store.GraphQLSchema(ctx, project)
		}
		if !check(doc, schema.Document, schema.Revision, err) {
			return false
		}
		if _, err = graphql.CompileProjectSchema(string(doc.Data), schema.Federated); err != nil {
			http.Error(w, "invalid GraphQL document: "+err.Error(), 400)
			return false
		}
	}
	return true
}
