package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync/atomic"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/graphql"
)

type graphSchemaEntry struct {
	project   int
	revision  int64
	schema    *graphql.Schema
	settings  *graphql.Generation
	mode      string
	recording bool
}

type graphSchemaCache [16]atomic.Pointer[graphSchemaEntry]

func (s *Rest) projectGraphQL(ctx context.Context, project int) (*graphSchemaEntry, error) {
	if local, ok := s.stubProvider.(*playbackStore); ok && local.graphQL != nil {
		return local.graphQL.entry, nil
	}
	store, ok := s.stubProvider.(graphqlSchemaStore)
	if !ok {
		return nil, nil
	}
	slot := &s.graphSchemas[project%len(s.graphSchemas)]
	entry := slot.Load()
	var known int64
	if entry != nil && entry.project == project {
		known = entry.revision
	}
	state, err := store.GraphQLRuntime(ctx, project, known)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if known != state.Revision {
		schema, err := graphql.CompileProjectSchema(state.Document, state.Federated)
		if err != nil {
			return nil, err
		}
		config, err := graphql.CompileGeneration([]byte(state.Generation))
		if err != nil {
			return nil, err
		}
		entry = &graphSchemaEntry{project: project, revision: state.Revision, schema: schema, settings: config, mode: state.Validation, recording: state.Recording}
		slot.Store(entry)
	}
	return entry, nil
}

func (s *Rest) serveGraphQLDefault(w http.ResponseWriter, r *http.Request, project int, path string, validation contractCheck, entry *graphSchemaEntry) {
	status, payload := generatedGraphQLResponse(w, r, entry)
	if status == http.StatusMethodNotAllowed {
		w.Header().Set("Allow", "POST")
	}
	response := &responseStatusWriter{ResponseWriter: w, validation: validation}
	s.writeStubResponse(response, r, models.RestStub{ResponseStatus: status}, payload, "application/json; charset=utf-8")
	if logger, ok := s.journalLogger(r); ok {
		_ = logger.RecordRestRequest(r.Context(), models.RestRequestLog{ProjectID: project, Method: r.Method, Path: path, Status: response.finalStatus(), Matched: status == http.StatusOK, GraphQLCapture: response.validation.graph.capture, ValidationIssues: response.validation.issues})
	}
}

func generatedGraphQLResponse(w http.ResponseWriter, r *http.Request, config *graphSchemaEntry) (int, []byte) {
	failure := func(status int, message string) (int, []byte) {
		body, _ := json.Marshal(map[string]any{"errors": []map[string]string{{"message": message}}})
		return status, body
	}
	var body []byte
	var err error
	if r.Method != http.MethodGet && r.Body != nil {
		body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				return failure(413, "GraphQL request exceeds 1 MiB")
			}
			return failure(400, "cannot read GraphQL request")
		}
	}
	data, err := graphql.Generate(config.schema, r, body, config.settings)
	if errors.Is(err, graphql.ErrGetMutation) {
		return failure(405, err.Error())
	}
	if err != nil {
		return failure(400, err.Error())
	}
	payload, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		return failure(500, "cannot encode GraphQL response")
	}
	if len(payload) > config.schema.ResponseLimit() {
		return failure(400, "generated GraphQL response exceeds the size limit")
	}
	return 200, payload
}
