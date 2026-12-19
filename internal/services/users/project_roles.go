package users

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type ProjectRoleStore interface {
	utils.ProjectAuthorizer
	ProjectSubjects(context.Context, int, bool) ([]models.ProjectSubject, error)
	SetProjectRole(context.Context, int, string, int, string) error
}

func RegisterProjectRoles(router *mux.Router, store ProjectRoleStore) {
	handler := utils.ProjectAccess(store, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		projectRoles(w, r, store)
	}))
	const base = "/projects/{project_id}/roles"
	router.Handle(base, handler).Methods("GET", "OPTIONS")
	router.Handle(base+"/{kind:user|team}/{subject_id}", handler).Methods("PUT", "DELETE", "OPTIONS")
	router.Handle(base+"/{kind:workspace}", handler).Methods("PUT", "DELETE", "OPTIONS")
}

func projectRoles(w http.ResponseWriter, r *http.Request, store ProjectRoleStore) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	vars := mux.Vars(r)
	project, err := strconv.ParseInt(vars["project_id"], 10, 32)
	if err != nil || project < 1 {
		http.Error(w, "invalid project ID", 400)
		return
	}
	ctx := r.Context()
	role := utils.ProjectRoleFromContext(ctx)
	if r.Method == "GET" {
		subjects, err := store.ProjectSubjects(ctx, int(project), role == "admin")
		if err != nil {
			projectRoleError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"role": role, "subjects": subjects})
		return
	}
	if role != "admin" {
		http.Error(w, "project administrator role required", 403)
		return
	}
	var id int64
	if vars["kind"] != "workspace" {
		id, err = strconv.ParseInt(vars["subject_id"], 10, 32)
		if err != nil || id < 1 {
			http.Error(w, "invalid user or team ID", 400)
			return
		}
	}
	var change struct {
		Role string `json:"role"`
	}
	if r.Method == "PUT" {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&change) != nil || dec.Decode(new(any)) != io.EOF ||
			change.Role != "read" && change.Role != "write" && change.Role != "admin" {
			http.Error(w, "expected a read, write or admin role", 400)
			return
		}
	}
	if err := store.SetProjectRole(ctx, int(project), vars["kind"], int(id), change.Role); err != nil {
		projectRoleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func projectRoleError(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "project, recipient or grant not found", http.StatusNotFound)
		return
	}
	http.Error(w, "project permissions unavailable", http.StatusInternalServerError)
}
