package rest

import (
	"SuperStub/internal/domain/models"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/openapigit"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type gitSettingsStore interface {
	CanUseGitKey(context.Context, string, int) (bool, error)
	OpenAPIGit(context.Context, int) (openapigit.Settings, error)
	SaveOpenAPIGit(context.Context, int, openapigit.Config, string) (openapigit.Settings, error)
	DeleteOpenAPIGit(context.Context, int, string) error
}

func (s *Rest) ManageOpenAPIGit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	vars := mux.Vars(r)
	project, err := strconv.Atoi(vars["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "Invalid project", 400)
		return
	}
	store, ok := s.stubProvider.(gitSettingsStore)
	if !ok {
		http.Error(w, "Git settings unavailable", 503)
		return
	}
	ctx := r.Context()
	revision := r.URL.Query().Get("revision")
	var result openapigit.Settings
	actor, _ := utils.PrincipalFromContext(ctx)
	authorized := func(id string) bool {
		if id == "" || actor.Role == "admin" {
			return true
		}
		allowed, err := store.CanUseGitKey(ctx, id, actor.UserID)
		if err != nil {
			http.Error(w, "Could not check SSH key access", 500)
			return false
		}
		if !allowed {
			http.Error(w, "SSH key access required", 403)
		}
		return allowed
	}
	if (r.Method == http.MethodDelete || r.Method == http.MethodPut) && actor.Role != "admin" && revision != "" {
		// A replacement or disconnect must also be authorized for the saved key.
		// The revision check in storage prevents a swap after this read.
		current, e := store.OpenAPIGit(ctx, project)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			gitOperationError(w, e)
			return
		}
		if !authorized(current.KeyID) {
			return
		}
	}
	switch r.Method {
	case http.MethodGet:
		result, err = store.OpenAPIGit(ctx, project)
		if errors.Is(err, sql.ErrNoRows) {
			w.WriteHeader(204)
			return
		}
	case http.MethodDelete:
		err = store.DeleteOpenAPIGit(ctx, project, revision)
	case http.MethodPut:
		var input openapigit.Config
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "Expected repository, branch and file", 400)
			return
		}
		if err := input.Validate(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if !authorized(input.KeyID) {
			return
		}
		result, err = store.SaveOpenAPIGit(ctx, project, input, revision)
	case http.MethodPost:
		result, err = store.OpenAPIGit(ctx, project)
		if err == nil && !authorized(result.KeyID) {
			return
		}
		if err == nil && result.Revision != revision {
			err = storage.ErrConflict
		}
		if err == nil {
			switch action := r.URL.Query().Get("action"); action {
			case "test", "":
				err = openapigit.TestConnection(ctx, project, result)
			case "pull", "push":
				err = s.syncGit(r, project, result, action == "push")
			default:
				http.Error(w, "Unknown Git action", 400)
				return
			}
		}
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err != nil {
		gitOperationError(w, err)
		return
	}
	if r.Method == http.MethodPost || r.Method == http.MethodDelete {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, result)
}

func gitOperationError(w http.ResponseWriter, err error) {
	var conflict *openapigit.Conflict
	switch {
	case errors.As(err, &conflict):
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		writeJSON(w, map[string]string{"code": "git_conflict", "token": conflict.Token, "message": conflict.Error()})
	case errors.Is(err, storage.ErrOpenAPIStubConflict), errors.Is(err, models.ErrUnknownRateLimit), errors.Is(err, openapigit.ErrPush):
		http.Error(w, err.Error(), 409)
	case errors.Is(err, openapigit.ErrFile), errors.Is(err, openapigit.ErrNoDocument), errors.Is(err, errGitContract):
		http.Error(w, err.Error(), 422)
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, "No Git settings for this project", 404)
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "Settings changed. Reload the latest version.", 409)
	case errors.Is(err, openapigit.ErrHost), errors.Is(err, openapigit.ErrConnection):
		http.Error(w, err.Error(), 422)
	case errors.Is(err, dbsource.ErrKey), errors.Is(err, openapigit.ErrGit):
		http.Error(w, err.Error(), 503)
	default:
		http.Error(w, "Git operation failed", 500)
	}
}

type gitSyncStore interface {
	contractStore
	SyncOpenAPIGit(context.Context, int, string, string, models.OpenAPIContract, models.OpenAPIStubGeneration, func(context.Context) error) error
}

var errGitContract = errors.New("the repository file cannot be applied as an OpenAPI 3.0 or 3.1 contract with the current generation settings")

func (s *Rest) syncGit(r *http.Request, project int, settings openapigit.Settings, push bool) error {
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	store, ok := s.stubProvider.(gitSyncStore)
	if !ok {
		return errors.New("Git sync unavailable")
	}
	contract, err := store.OpenAPIContract(ctx, project, 0)
	if errors.Is(err, sql.ErrNoRows) {
		contract = models.OpenAPIContract{Mode: "hard"}
	} else if err != nil {
		return err
	}
	if strconv.FormatInt(contract.Revision, 10) != r.URL.Query().Get("contractRevision") {
		return storage.ErrConflict
	}
	transfer, err := openapigit.Prepare(ctx, project, settings, contract.Document, push, r.URL.Query().Get("confirmation"))
	if err != nil {
		return err
	}
	defer transfer.Close()
	if push {
		return store.SyncOpenAPIGit(ctx, project, settings.Revision, transfer.Digest, contract, models.OpenAPIStubGeneration{}, transfer.Push)
	}
	if _, err := compileContract(ctx, transfer.Document, contract.ValidateResponses); err != nil {
		return errGitContract
	}
	contract.Document = transfer.Document
	generation := models.OpenAPIStubGeneration{PreviousGroups: previousOpenAPIGroups, Build: func(defaults bool) ([]models.RestStub, error) {
		stubs, err := compileOpenAPIWithDefaults([]byte(transfer.Document), project, true, true, defaults)
		if err != nil {
			return nil, errGitContract
		}
		return stubs, nil
	}}
	return store.SyncOpenAPIGit(ctx, project, settings.Revision, transfer.Digest, contract, generation, nil)
}
