package project

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
)

type EnvironmentCreator interface {
	CreateEnvironment(context.Context, map[string]string, int) (map[string]int, error)
}

func CreateEnvironment(store EnvironmentCreator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, ok := utils.PrincipalFromContext(r.Context())
		if !ok || principal.Role != "admin" && (principal.Role != "user" || principal.UserID <= 0) {
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		var req models.EnvironmentRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid environment request", http.StatusBadRequest)
			return
		}
		names, err := req.ProjectNames()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		owner := 0
		if principal.Role == "user" {
			owner = principal.UserID
		}
		ids, err := store.CreateEnvironment(r.Context(), names, owner)
		if errors.Is(err, storage.ErrConflict) {
			http.Error(w, "environment project name already exists", http.StatusConflict)
			return
		}
		if err != nil {
			http.Error(w, "could not create environment", http.StatusInternalServerError)
			return
		}
		profile := models.EnvironmentProfile{Services: make(map[string]models.EnvironmentService, len(ids))}
		for key, id := range ids {
			profile.Services[key] = models.EnvironmentService{Project: id}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(profile)
	}
}
