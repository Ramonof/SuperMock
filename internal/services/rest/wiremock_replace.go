package rest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type wireDocumentReplacer interface {
	ReplaceWireMappingsWithDocuments(context.Context, int, []models.RestStub, func([]models.RestStub) error, models.WireDocuments) ([]models.RestStub, error)
}

type wireReplacer interface {
	ReplaceWireMappings(context.Context, int, []models.RestStub, func([]models.RestStub) error) ([]models.RestStub, error)
}

var errMappingVersion = errors.New("mappings changed; pull again before replacing")

// ReplaceWireMock is distinct from additive POST import. Require the exact
// export version and a complete bundle, even when replacing with an empty set.
func (service *Rest) ReplaceWireMock(w http.ResponseWriter, r *http.Request) {
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project <= 0 {
		http.Error(w, "invalid project", 400)
		return
	}
	tags := r.Header.Values("If-Match")
	if len(tags) != 1 || tags[0] == "" || tags[0] == "*" {
		http.Error(w, "supply the exported ETag as If-Match", 428)
		return
	}
	stubs, docs, ok := readWireUpload(w, r, project)
	if !ok || !service.checkProxyPermissions(w, project, stubs) || !service.validateWireDocuments(w, r, project, docs) {
		return
	}
	writer, ok := service.stubSaver.(wireReplacer)
	if !ok {
		http.Error(w, "mapping replacement unavailable", 500)
		return
	}
	check := func(current []models.RestStub) error {
		_, tag, err := wireSnapshot(current)
		if err != nil {
			return storage.ErrConflict
		}
		if tag != tags[0] {
			return errMappingVersion
		}
		return nil
	}
	var saved []models.RestStub
	if docs != nil {
		publisher, ok := service.stubSaver.(wireDocumentReplacer)
		if !ok {
			http.Error(w, "atomic document replacement unavailable", 500)
			return
		}
		saved, err = publisher.ReplaceWireMappingsWithDocuments(r.Context(), project, stubs, check, *docs)
	} else {
		saved, err = writer.ReplaceWireMappings(r.Context(), project, stubs, check)
	}
	switch {
	case errors.Is(err, errMappingVersion), errors.Is(err, grpcschema.ErrVersionChanged):
		http.Error(w, err.Error(), 412)
	case errors.Is(err, grpcschema.ErrPackageConflict):
		http.Error(w, err.Error(), 409)
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "mapping conflict or project uses managed or non-exportable stubs", 409)
	case errors.Is(err, models.ErrUnknownRateLimit):
		http.Error(w, err.Error(), 400)
	case errors.Is(err, storage.ErrAppNotFound):
		http.NotFound(w, r)
	case err != nil:
		http.Error(w, "could not replace mappings", 500)
	default:
		wireVersionHeaders(w, saved, docs)
		w.WriteHeader(http.StatusNoContent)
	}
}

func readCompleteWireBundle(w http.ResponseWriter, r *http.Request, project int) ([]models.RestStub, *models.WireDocuments, bool) {
	var bundle struct {
		wireBundle
		Documents *models.WireDocuments `json:"documents"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, wireProjectLimit))
	dec.DisallowUnknownFields()
	err := dec.Decode(&bundle)
	if err == nil && bundle.Mappings != nil {
		if next := dec.Decode(new(any)); next != io.EOF {
			if next == nil {
				next = errors.New("multiple documents")
			}
			err = next
		}
	}
	if err != nil || bundle.Mappings == nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "mapping bundle exceeds 20 MiB", 413)
			return nil, nil, false
		}
		http.Error(w, "expected one WireMock mappings bundle", 400)
		return nil, nil, false
	}
	stubs, ok := validateWireMappings(w, project, bundle.Mappings)
	return stubs, bundle.Documents, ok
}
