package rest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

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
	stubs, ok := readCompleteWireBundle(w, r, project)
	if !ok {
		return
	}
	writer, ok := service.stubSaver.(wireReplacer)
	if !ok {
		http.Error(w, "mapping replacement unavailable", 500)
		return
	}
	saved, err := writer.ReplaceWireMappings(r.Context(), project, stubs, func(current []models.RestStub) error {
		_, tag, err := wireSnapshot(current)
		if err != nil {
			return storage.ErrConflict
		}
		if tag != tags[0] {
			return errMappingVersion
		}
		return nil
	})
	switch {
	case errors.Is(err, errMappingVersion):
		http.Error(w, err.Error(), 412)
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "mapping conflict or project uses managed or non-exportable stubs", 409)
	case errors.Is(err, models.ErrUnknownRateLimit):
		http.Error(w, err.Error(), 400)
	case errors.Is(err, storage.ErrAppNotFound):
		http.NotFound(w, r)
	case err != nil:
		http.Error(w, "could not replace mappings", 500)
	default:
		if _, tag, err := wireSnapshot(saved); err == nil {
			w.Header().Set("X-SuperMock-Mappings-Version", tag)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func readCompleteWireBundle(w http.ResponseWriter, r *http.Request, project int) ([]models.RestStub, bool) {
	var bundle wireBundle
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
			return nil, false
		}
		http.Error(w, "expected one WireMock mappings bundle", 400)
		return nil, false
	}
	return validateWireMappings(w, project, bundle.Mappings)
}
