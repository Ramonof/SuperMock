package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/directory"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/openapigit"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type gitKeyStore interface {
	GitKeySubjects(context.Context, string) ([]models.SourceSubject, error)
	SetGitKeyAccess(context.Context, string, string, int, bool) error
	GitKeys(context.Context, int, bool, string, int, int) ([]openapigit.SSHKey, int, error)
	CreateGitKey(context.Context, string, string) (openapigit.SSHKey, error)
	RenameGitKey(context.Context, string, string) (openapigit.SSHKey, error)
	DeleteGitKey(context.Context, string) error
}

func (s *Rest) RegisterGitKeys(router *mux.Router) {
	admin := utils.AdminOnly(http.HandlerFunc(s.manageGitKeys))
	router.HandleFunc("/git-keys", s.manageGitKeys).Methods("GET", "OPTIONS")
	router.Handle("/git-keys", admin).Methods("POST")
	router.Handle("/git-keys/{key_id}/roles", admin).Methods("GET", "OPTIONS")
	router.Handle("/git-keys/{key_id}/roles/{kind:user|team}/{subject_id}", admin).Methods("PUT", "DELETE", "OPTIONS")
	router.Handle("/git-keys/{key_id}", admin).Methods("PUT", "DELETE", "OPTIONS")
}

func (s *Rest) manageGitKeys(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	store, ok := s.stubProvider.(gitKeyStore)
	if !ok {
		http.Error(w, "Git keys unavailable", 503)
		return
	}
	ctx := r.Context()
	id := mux.Vars(r)["key_id"]
	if id != "" {
		if parsed, err := uuid.Parse(id); err != nil || parsed.String() != id {
			http.Error(w, "Invalid key ID", 400)
			return
		}
	}
	if id != "" && (r.Method == http.MethodGet || mux.Vars(r)["kind"] != "") {
		gitKeyAccess(w, r, store, id)
		return
	}
	var key openapigit.SSHKey
	var err error
	switch r.Method {
	case http.MethodGet:
		page, e := directory.Paginated(r.URL)
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		actor, ok := utils.PrincipalFromContext(ctx)
		if !ok || (actor.Role != "admin" && (actor.UserID <= 0 || actor.Role != "user")) {
			http.Error(w, "authentication required", 401)
			return
		}
		keys, total, e := store.GitKeys(ctx, actor.UserID, actor.Role == "admin", page.Filter, page.Limit, page.Offset())
		if e != nil {
			http.Error(w, "Could not list Git keys", 500)
			return
		}
		writeJSON(w, directory.Result(page, "keys", keys, total))
		return
	case http.MethodDelete:
		err = store.DeleteGitKey(ctx, id)
	case http.MethodPost, http.MethodPut:
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		var input struct {
			Name       string          `json:"name"`
			Repository json.RawMessage `json:"repository"`
		}
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || (r.Method == http.MethodPut && input.Repository != nil) {
			http.Error(w, "Invalid Git key request", 400)
			return
		}
		name := strings.TrimSpace(input.Name)
		var repository string
		if r.Method == http.MethodPost && json.Unmarshal(input.Repository, &repository) != nil {
			http.Error(w, "Expected SSH repository", 400)
			return
		}
		if !openapigit.ValidKeyName(name) {
			http.Error(w, openapigit.ErrKeyName.Error(), 400)
			return
		}
		if r.Method == http.MethodPost {
			if _, e := (openapigit.Config{Repository: repository}).Remote(); e != nil {
				http.Error(w, e.Error(), 400)
				return
			}
			key, err = store.CreateGitKey(ctx, name, repository)
		} else {
			key, err = store.RenameGitKey(ctx, id, name)
		}
	default:
		w.WriteHeader(405)
		return
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, "Git key not found", 404)
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "Key name already exists or key is in use", 409)
	case errors.Is(err, dbsource.ErrKey):
		http.Error(w, err.Error(), 503)
	case err != nil:
		http.Error(w, "Git key operation failed", 500)
	case r.Method == http.MethodDelete:
		w.WriteHeader(204)
	default:
		if r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusCreated)
		}
		writeJSON(w, key)
	}
}

func gitKeyAccess(w http.ResponseWriter, r *http.Request, store gitKeyStore, key string) {
	vars := mux.Vars(r)
	var err error
	if r.Method == http.MethodGet {
		var subjects []models.SourceSubject
		subjects, err = store.GitKeySubjects(r.Context(), key)
		if err == nil {
			writeJSON(w, subjects)
			return
		}
	} else {
		id, e := strconv.ParseInt(vars["subject_id"], 10, 32)
		if e != nil || id <= 0 {
			http.Error(w, "Invalid user or team", 400)
			return
		}
		err = store.SetGitKeyAccess(r.Context(), key, vars["kind"], int(id), r.Method == http.MethodPut)
		if err == nil {
			w.WriteHeader(204)
			return
		}
	}
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "Key, user or team not found", 404)
		return
	}
	http.Error(w, "Git key access unavailable", 500)
}
