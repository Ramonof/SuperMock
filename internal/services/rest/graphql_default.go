package rest

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync/atomic"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/graphql"
	"github.com/vektah/gqlparser/v2/ast"
)

type graphSchemaEntry struct {
	project  int
	revision int64
	schema   *ast.Schema
	settings *graphql.Generation
}

type graphSchemaCache [16]atomic.Pointer[graphSchemaEntry]

func (s *Rest) serveGraphQLDefault(w http.ResponseWriter, r *http.Request, project int, path string, validation contractCheck) bool {
	store, ok := s.stubProvider.(graphqlSchemaStore)
	if !ok {
		return false
	}
	slot := &s.graphSchemas[project%len(s.graphSchemas)]
	entry := slot.Load()
	var known int64
	if entry != nil && entry.project == project {
		known = entry.revision
	}
	revision, document, settings, err := store.GraphQLRuntime(r.Context(), project, known)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		http.Error(w, "schema storage unavailable", 500)
		return true
	}
	if known != revision {
		schema, err := graphql.CompileSchema(document)
		if err != nil {
			http.Error(w, "stored GraphQL schema is invalid", 500)
			return true
		}
		config, err := graphql.CompileGeneration([]byte(settings))
		if err != nil {
			http.Error(w, "stored GraphQL generation settings are invalid", 500)
			return true
		}
		entry = &graphSchemaEntry{project, revision, schema, config}
		slot.Store(entry)
	}
	status, payload := generatedGraphQLResponse(w, r, entry)
	response := &responseStatusWriter{ResponseWriter: w, validation: validation}
	s.writeStubResponse(response, r, models.RestStub{ResponseStatus: status}, payload, "application/json; charset=utf-8")
	if logger, ok := s.stubProvider.(requestLogger); ok {
		_ = logger.RecordRestRequest(r.Context(), models.RestRequestLog{ProjectID: project, Method: r.Method, Path: path, Status: response.finalStatus(), Matched: status == http.StatusOK, ValidationIssues: response.validation.issues})
	}
	return true
}

func generatedGraphQLResponse(w http.ResponseWriter, r *http.Request, config *graphSchemaEntry) (int, []byte) {
	failure := func(status int, message string) (int, []byte) {
		body, _ := json.Marshal(map[string]any{"errors": []map[string]string{{"message": message}}})
		return status, body
	}
	var body []byte
	var err error
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				return failure(413, "GraphQL request exceeds 1 MiB")
			}
			return failure(400, "cannot read GraphQL request")
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		return failure(405, "use GET or POST for GraphQL requests")
	}
	data, err := graphql.Generate(config.schema, r, body, config.settings)
	if errors.Is(err, graphql.ErrGetMutation) {
		w.Header().Set("Allow", "POST")
		return failure(405, err.Error())
	}
	if err != nil {
		return failure(400, err.Error())
	}
	payload, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		return failure(500, "cannot encode GraphQL response")
	}
	if len(payload) > 1<<20 {
		return failure(400, "generated GraphQL response exceeds 1 MiB")
	}
	return 200, payload
}
