package rest

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strconv"

	"SuperStub/internal/graphql"
	"github.com/gorilla/mux"
)

type graphqlSchemaStore interface {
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
