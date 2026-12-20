package project

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/gorilla/mux"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type Saver interface {
	SaveProject(
		ctx context.Context,
		stub models.Project,
	) (models.Project, error)
}

type Provider interface {
	GetByIdProject(
		ctx context.Context,
		stubId int,
	) (models.Project, error)
	GetAllProjects(
		ctx context.Context,
	) ([]models.Project, error)
}

type UserProjectLister interface {
	GetProjectsForUser(ctx context.Context, userID int) ([]models.Project, error)
}

type UserProjectSaver interface {
	CreateProjectForUser(ctx context.Context, project models.Project, userID int) (models.Project, error)
}

type Updater interface {
	UpdateMockAPI(context.Context, int, int, models.MockAPIUpdate) (models.MockAPI, error)
}

type Project struct {
	saver    Saver
	provider Provider
	updater  Updater
}

func New(saver Saver, provider Provider, updater Updater) *Project {
	return &Project{saver, provider, updater}
}

func (service *Project) GetAll(w http.ResponseWriter, r *http.Request) {
	var stubs []models.Project
	principal, authenticated := utils.PrincipalFromContext(r.Context())
	var err error
	if authenticated && principal.Role == "user" {
		lister, ok := service.provider.(UserProjectLister)
		if !ok {
			http.Error(w, "project listing unavailable", http.StatusInternalServerError)
			return
		}
		stubs, err = lister.GetProjectsForUser(r.Context(), principal.UserID)
	} else {
		stubs, err = service.provider.GetAllProjects(r.Context())
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	writeJSON(w, stubs)
}

func (service *Project) GetById(w http.ResponseWriter, r *http.Request) {
	params := mux.Vars(r)
	id, err := strconv.Atoi(params["project_id"])
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	stub, err := service.provider.GetByIdProject(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, stub)
}

func (service *Project) Create(w http.ResponseWriter, r *http.Request) {
	var stub models.Project
	err := json.NewDecoder(r.Body).Decode(&stub)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if principal, authenticated := utils.PrincipalFromContext(r.Context()); authenticated && principal.Role == "user" {
		ownerSaver, ok := service.saver.(UserProjectSaver)
		if !ok {
			http.Error(w, "project creation unavailable", http.StatusInternalServerError)
			return
		}
		stub, err = ownerSaver.CreateProjectForUser(r.Context(), stub, principal.UserID)
	} else {
		stub, err = service.saver.SaveProject(r.Context(), stub)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, stub)
}

func (service *Project) Update(w http.ResponseWriter, r *http.Request) {
	actor, ok := utils.PrincipalFromContext(r.Context())
	if !ok || actor.UserID < 1 {
		http.Error(w, "authentication required", 401)
		return
	}
	id, err := strconv.ParseInt(mux.Vars(r)["project_id"], 10, 32)
	var input struct {
		Name string `json:"name"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil || id < 1 || decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || strings.TrimSpace(input.Name) == "" || strings.ContainsRune(input.Name, 0) {
		http.Error(w, "invalid project update", 400)
		return
	}
	name := strings.TrimSpace(input.Name)
	saved, err := service.updater.UpdateMockAPI(r.Context(), actor.UserID, int(id), models.MockAPIUpdate{Name: &name})
	switch {
	case errors.Is(err, storage.ErrNotProjectAdmin):
		http.Error(w, "project administrator required", 403)
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "project name already in use", 409)
	case err != nil:
		http.Error(w, "could not update project", 500)
	default:
		writeJSON(w, models.Project{ID: saved.ID, Name: saved.Name, CreatedAt: saved.CreatedDate})
	}
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(value)
}
