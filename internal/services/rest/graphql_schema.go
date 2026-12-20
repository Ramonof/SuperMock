package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/graphql"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type graphqlSchemaStore interface {
	GraphQLRuntime(context.Context, int, int64) (models.GraphQLRuntime, error)
	PutGraphQLRecording(context.Context, int, bool) error
	PutGraphQLValidation(context.Context, int, string) error
	PutGraphQLGenerationAtRevision(context.Context, int, string, *int64) error
	GraphQLSchema(context.Context, int) (models.GraphQLRuntime, error)
	PutGraphQLSchemaAtRevision(context.Context, int, string, bool, *int64) error
	DeleteGraphQLSchemaAtRevision(context.Context, int, *int64) error
}

func (s *Rest) ManageGraphQLSchema(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "invalid project", 400)
		return
	}
	store, ok := s.stubProvider.(graphqlSchemaStore)
	if !ok {
		http.Error(w, "schema storage unavailable", 500)
		return
	}
	ctx := r.Context()
	view := r.URL.Query().Get("view")
	var revision *int64
	if values, ok := r.URL.Query()["revision"]; ok {
		value, parseErr := strconv.ParseInt(values[0], 10, 64)
		schemaWrite := view == "" && (r.Method == http.MethodPut || r.Method == http.MethodDelete && value > 0)
		generationWrite := view == "generation" && r.Method == http.MethodPut && value > 0
		if len(values) != 1 || parseErr != nil || value < 0 || !(schemaWrite || generationWrite) {
			http.Error(w, "invalid schema revision", 400)
			return
		}
		revision = &value
	}
	switch view {
	case "":
	case "configuration":
		if r.Method != http.MethodGet {
			http.Error(w, "use GET for the schema configuration", 405)
			return
		}
	case "generation", "generation-configuration":
		manageGraphQLGeneration(w, r, store, project, revision, view == "generation-configuration")
		return
	case "recording":
		manageGraphQLRecording(w, r, store, project)
		return
	case "validation":
		manageGraphQLValidation(w, r, store, project)
		return
	default:
		http.Error(w, "unknown schema view", 400)
		return
	}
	switch r.Method {
	case http.MethodGet:
		var state models.GraphQLRuntime
		state, err = store.GraphQLSchema(ctx, project)
		if err == nil {
			if r.URL.Query().Get("view") == "configuration" {
				w.Header().Set("Cache-Control", "no-store")
				writeJSON(w, map[string]any{"document": state.Document, "federated": state.Federated, "revision": strconv.FormatInt(state.Revision, 10)})
				return
			}
			w.Header().Set("Content-Type", "application/graphql; charset=utf-8")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = io.WriteString(w, state.Document)
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
	case http.MethodPut:
		data, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, graphql.MaxSchemaBytes))
		if readErr != nil {
			contractReadError(w, readErr)
			return
		}
		document := string(data)
		federated := false
		if values, present := r.URL.Query()["federation"]; present {
			if len(values) != 1 || values[0] != "true" && values[0] != "false" {
				http.Error(w, "federation must be true or false", 400)
				return
			}
			federated = values[0] == "true"
		}
		if _, validationErr := graphql.CompileProjectSchema(document, federated); validationErr != nil {
			http.Error(w, validationErr.Error(), 400)
			return
		}
		err = store.PutGraphQLSchemaAtRevision(ctx, project, document, federated, revision)
	case http.MethodDelete:
		err = store.DeleteGraphQLSchemaAtRevision(ctx, project, revision)
	default:
		http.Error(w, "unsupported method", 405)
		return
	}
	if errors.Is(err, storage.ErrConflict) {
		http.Error(w, "schema changed; reload before saving", http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, "schema storage unavailable", 500)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func manageGraphQLGeneration(w http.ResponseWriter, r *http.Request, store graphqlSchemaStore, project int, revision *int64, configuration bool) {
	if configuration && r.Method != http.MethodGet {
		http.Error(w, "use GET for the generation configuration", 405)
		return
	}
	var err error
	switch r.Method {
	case http.MethodGet:
		var state models.GraphQLRuntime
		state, err = store.GraphQLRuntime(r.Context(), project, -1)
		if err == nil {
			if configuration {
				w.Header().Set("Cache-Control", "no-store")
				writeJSON(w, map[string]any{"settings": json.RawMessage(state.Generation), "revision": strconv.FormatInt(state.Revision, 10)})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, state.Generation)
			return
		}
	case http.MethodPut:
		data, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if readErr != nil {
			contractReadError(w, readErr)
			return
		}
		if _, bad := graphql.CompileGeneration(data); bad != nil {
			http.Error(w, bad.Error(), 400)
			return
		}
		err = store.PutGraphQLGenerationAtRevision(r.Context(), project, string(data), revision)
		if errors.Is(err, storage.ErrConflict) {
			http.Error(w, "generation settings changed; reload before saving", http.StatusConflict)
			return
		}
	default:
		http.Error(w, "use GET or PUT for generation settings", 405)
		return
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, "project has no GraphQL schema", 404)
	case err != nil:
		http.Error(w, "schema storage unavailable", 500)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func manageGraphQLValidation(w http.ResponseWriter, r *http.Request, store graphqlSchemaStore, project int) {
	var err error
	switch r.Method {
	case http.MethodGet:
		var state models.GraphQLRuntime
		state, err = store.GraphQLRuntime(r.Context(), project, -1)
		if err == nil {
			writeJSON(w, map[string]string{"mode": state.Validation})
			return
		}
	case http.MethodPut:
		data, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
		if readErr != nil {
			contractReadError(w, readErr)
			return
		}
		var setting map[string]string
		if json.Unmarshal(data, &setting) != nil || len(setting) != 1 {
			http.Error(w, "supply a validation mode", 400)
			return
		}
		mode := setting["mode"]
		if mode != "off" && mode != "soft" && mode != "hard" {
			http.Error(w, "expected off, soft or hard", 400)
			return
		}
		err = store.PutGraphQLValidation(r.Context(), project, mode)
	default:
		http.Error(w, "use GET or PUT for validation settings", 405)
		return
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, "project has no GraphQL schema", 404)
	case err != nil:
		http.Error(w, "schema storage unavailable", 500)
	default:
		w.WriteHeader(204)
	}
}
