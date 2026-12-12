package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"SuperStub/internal/graphql"
	"github.com/gorilla/mux"
)

type graphqlSchemaStore interface {
	GraphQLRuntime(context.Context, int, int64) (int64, string, string, string, bool, error)
	PutGraphQLRecording(context.Context, int, bool) error
	PutGraphQLValidation(context.Context, int, string) error
	PutGraphQLGeneration(context.Context, int, string) error
	GraphQLSchema(context.Context, int) (string, error)
	PutGraphQLSchema(context.Context, int, string) error
	DeleteGraphQLSchema(context.Context, int) error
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
	switch r.URL.Query().Get("view") {
	case "":
	case "generation":
		manageGraphQLGeneration(w, r, store, project)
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
		var document string
		document, err = store.GraphQLSchema(ctx, project)
		if err == nil {
			w.Header().Set("Content-Type", "application/graphql; charset=utf-8")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = io.WriteString(w, document)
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
		if _, validationErr := graphql.CompileSchema(document); validationErr != nil {
			http.Error(w, validationErr.Error(), 400)
			return
		}
		err = store.PutGraphQLSchema(ctx, project, document)
	case http.MethodDelete:
		err = store.DeleteGraphQLSchema(ctx, project)
	default:
		http.Error(w, "unsupported method", 405)
		return
	}
	if err != nil {
		http.Error(w, "schema storage unavailable", 500)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func manageGraphQLGeneration(w http.ResponseWriter, r *http.Request, store graphqlSchemaStore, project int) {
	var err error
	switch r.Method {
	case http.MethodGet:
		var settings string
		_, _, settings, _, _, err = store.GraphQLRuntime(r.Context(), project, -1)
		if err == nil {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, settings)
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
		err = store.PutGraphQLGeneration(r.Context(), project, string(data))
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
		var mode string
		_, _, _, mode, _, err = store.GraphQLRuntime(r.Context(), project, -1)
		if err == nil {
			writeJSON(w, map[string]string{"mode": mode})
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
