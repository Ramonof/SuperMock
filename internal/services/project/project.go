package project

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/gorilla/mux"
	"log/slog"
	"net/http"
	"strconv"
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
	UpdateProject(
		ctx context.Context,
		stub models.Project,
	) (int64, error)
}

type Deleter interface {
	DeleteProject(
		ctx context.Context,
		projectId string,
		stubId string,
	) (int64, error)
}

type Project struct {
	log      *slog.Logger
	saver    Saver
	provider Provider
	updater  Updater
	deleter  Deleter
}

func New(log *slog.Logger, saver Saver, provider Provider, updater Updater, deleter Deleter) *Project {
	return &Project{log, saver, provider, updater, deleter}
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

	json.NewEncoder(w).Encode(stubs)
}

func (service *Project) GetById(w http.ResponseWriter, r *http.Request) {
	params := mux.Vars(r)
	id, err := strconv.Atoi(params["project_id"])
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	stub, err := service.provider.GetByIdProject(context.TODO(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	json.NewEncoder(w).Encode(stub)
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
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(stub)
}

func (service *Project) Update(w http.ResponseWriter, r *http.Request) {
	params := mux.Vars(r)
	id := params["id"]
	var stub models.Project
	err := json.NewDecoder(r.Body).Decode(&stub)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	_, err = service.updater.UpdateProject(context.TODO(), stub)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	stub.ID, _ = strconv.Atoi(id)
	stub.CreatedAt = "now" // Placeholder
	json.NewEncoder(w).Encode(stub)
}

func (service *Project) DeleteProject(w http.ResponseWriter, r *http.Request) {
	params := mux.Vars(r)
	id := params["id"]
	projectId := params["project_id"]

	_, err := service.deleter.DeleteProject(context.TODO(), projectId, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
