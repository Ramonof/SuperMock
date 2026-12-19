package users

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	storageerrors "SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type Store interface {
	UserByID(context.Context, int) (models.User, error)
	ListUsers(context.Context) ([]models.User, error)
	CreateUser(context.Context, string, string, string) (models.User, error)
	AddProjectMember(context.Context, int, int) error
	RemoveProjectMember(context.Context, int, int) (int64, error)
}

type Service struct{ store Store }

func New(store Store) *Service { return &Service{store: store} }

func (service *Service) List(w http.ResponseWriter, r *http.Request) {
	users, err := service.store.ListUsers(r.Context())
	if err != nil {
		http.Error(w, "failed to list users", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(users)
}

func (service *Service) Create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid user payload", http.StatusBadRequest)
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	if input.Role == "" {
		input.Role = "user"
	}
	if input.Username == "" || len(input.Username) > 80 || !utf8.ValidString(input.Username) || strings.IndexFunc(input.Username, unicode.IsControl) >= 0 || len(input.Password) < 12 || len(input.Password) > 72 || input.Role != "user" && input.Role != "admin" {
		http.Error(w, "username, a password of 12 to 72 bytes, and role user or admin are required", http.StatusBadRequest)
		return
	}
	user, err := service.store.CreateUser(r.Context(), input.Username, input.Password, input.Role)
	if err != nil {
		if errors.Is(err, storageerrors.ErrConflict) {
			http.Error(w, "username already exists", http.StatusConflict)
			return
		}
		if errors.Is(err, context.Canceled) {
			http.Error(w, "request canceled", http.StatusRequestTimeout)
			return
		}
		http.Error(w, "failed to create user", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(user)
}

func (service *Service) AddProjectMember(w http.ResponseWriter, r *http.Request) {
	var projectID, userID int
	if parsed, err := strconv.Atoi(mux.Vars(r)["project_id"]); err != nil || parsed < 1 {
		http.Error(w, "invalid project id", http.StatusBadRequest)
		return
	} else {
		projectID = parsed
	}
	if parsed, err := strconv.Atoi(mux.Vars(r)["user_id"]); err != nil || parsed < 1 {
		http.Error(w, "invalid user id", http.StatusBadRequest)
		return
	} else {
		userID = parsed
	}
	if err := service.store.AddProjectMember(r.Context(), projectID, userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "failed to assign project access", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (service *Service) RemoveProjectMember(w http.ResponseWriter, r *http.Request) {
	projectID, projectErr := strconv.Atoi(mux.Vars(r)["project_id"])
	userID, userErr := strconv.Atoi(mux.Vars(r)["user_id"])
	if projectErr != nil || userErr != nil || projectID < 1 || userID < 1 {
		http.Error(w, "invalid project or user id", http.StatusBadRequest)
		return
	}
	deleted, err := service.store.RemoveProjectMember(r.Context(), projectID, userID)
	if err != nil {
		http.Error(w, "failed to revoke project access", http.StatusInternalServerError)
		return
	}
	if deleted == 0 {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
