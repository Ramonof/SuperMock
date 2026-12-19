package rest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
)

type wireProjectCreator interface {
	CreateWireProject(context.Context, string, int, []models.RestStub) (int, []models.RestStub, error)
}

func (service *Rest) CreateWireProject(w http.ResponseWriter, r *http.Request) {
	principal, ok := utils.PrincipalFromContext(r.Context())
	if !ok || principal.Role != "admin" && (principal.Role != "user" || principal.UserID <= 0) {
		http.Error(w, "authentication required", 401)
		return
	}
	query := r.URL.Query()
	name := strings.TrimSpace(query.Get("name"))
	if len(query) != 1 || len(query["name"]) != 1 || name == "" || len(name) > 512 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		http.Error(w, "expected a single project name up to 512 bytes", 400)
		return
	}
	stubs, ok := readCompleteWireBundle(w, r, 0)
	if !ok {
		return
	}
	writer, ok := service.stubSaver.(wireProjectCreator)
	if !ok {
		http.Error(w, "project creation unavailable", 500)
		return
	}
	owner := 0
	if principal.Role == "user" {
		owner = principal.UserID
	}
	id, saved, err := writer.CreateWireProject(r.Context(), name, owner, stubs)
	switch {
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "project name or mappings conflict", 409)
	case errors.Is(err, models.ErrUnknownRateLimit):
		http.Error(w, err.Error(), 400)
	case err != nil:
		http.Error(w, "could not create project with mappings", 500)
	default:
		if _, tag, err := wireSnapshot(saved); err == nil {
			w.Header().Set("X-SuperMock-Mappings-Version", tag)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "name": name, "imported": len(stubs)})
	}
}
