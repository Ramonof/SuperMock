package rest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
)

type wireHostCreator interface {
	CreateWireProjectAtHost(context.Context, string, string, int, []models.RestStub, models.WireDocuments) (int, []models.RestStub, error)
}

type wireDocumentCreator interface {
	CreateWireProjectWithDocuments(context.Context, string, int, []models.RestStub, models.WireDocuments) (int, []models.RestStub, error)
}

type wireProjectCreator interface {
	CreateWireProject(context.Context, string, int, []models.RestStub) (int, []models.RestStub, error)
}

func wireProjectName(w http.ResponseWriter, r *http.Request) (string, bool) {
	query := r.URL.Query()
	name := strings.TrimSpace(query.Get("name"))
	if len(query) != 1 || len(query["name"]) != 1 || name == "" || len(name) > 512 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		http.Error(w, "expected a single project name up to 512 bytes", 400)
		return "", false
	}
	return name, true
}

func (service *Rest) CreateWireProject(w http.ResponseWriter, r *http.Request) {
	principal, ok := utils.PrincipalFromContext(r.Context())
	if !ok || principal.Role != "admin" && (principal.Role != "user" || principal.UserID <= 0) {
		http.Error(w, "authentication required", 401)
		return
	}
	name, ok := wireProjectName(w, r)
	if !ok {
		return
	}
	stubs, docs, ok := readWireUpload(w, r, 0)
	if !ok || !service.validateWireDocuments(w, r, 0, docs) {
		return
	}
	service.saveWireProject(w, r, principal, name, "", stubs, docs)
}

func (service *Rest) saveWireProject(w http.ResponseWriter, r *http.Request, principal utils.Principal, name, hostname string, stubs []models.RestStub, docs *models.WireDocuments) {
	writer, ok := service.stubSaver.(wireProjectCreator)
	if !ok {
		http.Error(w, "project creation unavailable", 500)
		return
	}
	owner := 0
	if principal.Role == "user" {
		owner = principal.UserID
	}
	var id int
	var saved []models.RestStub
	var err error
	if hostname != "" {
		creator, ok := service.stubSaver.(wireHostCreator)
		if !ok {
			http.Error(w, "host reservation unavailable", 500)
			return
		}
		var documents models.WireDocuments
		if docs != nil {
			documents = *docs
		}
		id, saved, err = creator.CreateWireProjectAtHost(r.Context(), name, hostname, owner, stubs, documents)
	} else if docs != nil {
		publisher, ok := service.stubSaver.(wireDocumentCreator)
		if !ok {
			http.Error(w, "atomic document creation unavailable", 500)
			return
		}
		id, saved, err = publisher.CreateWireProjectWithDocuments(r.Context(), name, owner, stubs, *docs)
	} else {
		id, saved, err = writer.CreateWireProject(r.Context(), name, owner, stubs)
	}
	switch {
	case errors.Is(err, grpcschema.ErrPackageConflict):
		http.Error(w, err.Error(), 409)
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "project name, hostname or mappings conflict", 409)
	case errors.Is(err, models.ErrUnknownRateLimit):
		http.Error(w, err.Error(), 400)
	case err != nil:
		http.Error(w, "could not create project with mappings", 500)
	default:
		wireVersionHeaders(w, saved, docs)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "name": name, "imported": len(stubs)})
	}
}
