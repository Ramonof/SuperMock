package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type mappingImport struct {
	Mappings []mappingInput `json:"mappings"`
	Meta     *struct {
		Total int `json:"total"`
	} `json:"meta"`
	Options struct {
		DuplicatePolicy string `json:"duplicatePolicy"`
		DeleteOthers    bool   `json:"deleteAllNotInImport"`
	} `json:"importOptions"`
}

// encoding/json normally folds object keys by case. For an import that
// can remove unlisted stubs, "Mappings" must never override "mappings".
func (b *mappingImport) UnmarshalJSON(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for name, value := range fields {
		var target any
		switch name {
		case "mappings":
			target = &b.Mappings
		case "meta":
			target = &b.Meta
		case "importOptions":
			var opts map[string]json.RawMessage
			if err := json.Unmarshal(value, &opts); err != nil {
				return err
			}
			for k := range opts {
				if k != "duplicatePolicy" && k != "deleteAllNotInImport" {
					return errors.New("unknown import option")
				}
			}
			target = &b.Options
		default:
			return errors.New("unknown mapping bundle field")
		}
		dec := json.NewDecoder(bytes.NewReader(value))
		dec.DisallowUnknownFields()
		if err := dec.Decode(target); err != nil {
			return err
		}
	}
	return nil
}

type mappingImporter interface {
	ImportMappings(context.Context, int, []models.RestStub, bool, bool) error
}

func (s *Rest) ImportMappings(w http.ResponseWriter, r *http.Request) {
	project, _, ok := mappingTarget(w, r)
	if !ok {
		return
	}
	if r.URL.RawQuery != "" {
		http.Error(w, "unexpected query parameters", 400)
		return
	}
	var bundle mappingImport
	if !decodeMappingBody(w, r, &bundle) {
		return
	}
	if bundle.Mappings == nil {
		http.Error(w, "expected a mappings array", 400)
		return
	}
	policy := bundle.Options.DuplicatePolicy
	if policy != "" && policy != "IGNORE" && policy != "OVERWRITE" {
		http.Error(w, "duplicatePolicy must be IGNORE or OVERWRITE", 400)
		return
	}
	if bundle.Options.DeleteOthers && bundle.Meta != nil && bundle.Meta.Total != len(bundle.Mappings) {
		http.Error(w, "cannot replace mappings with an incomplete page", 400)
		return
	}
	native := mux.Vars(r)["scope"] == "projects"
	stubs := make([]models.RestStub, 0, len(bundle.Mappings))
	for _, item := range bundle.Mappings {
		if item.Persistent != nil && !*item.Persistent {
			http.Error(w, "temporary mappings are not supported", 400)
			return
		}
		row, err := item.stub(project)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		// Local IDs are references to existing project rows only. They must
		// never allocate sequence values or retarget another project's stub.
		if n, err := strconv.ParseUint(item.ID, 10, 31); native && err == nil && n > 0 && item.UUID == "" {
			row.ID = int(n)
		} else {
			row.MappingUUID, ok = mappingUUID(item.wireMapping)
			if !ok {
				http.Error(w, "invalid mapping UUID", 400)
				return
			}
		}
		stubs = append(stubs, row)
	}
	if !s.checkProxyPermissions(w, project, stubs) {
		return
	}
	store, ok := s.stubSaver.(mappingImporter)
	if !ok {
		http.Error(w, "mapping import unavailable", 500)
		return
	}
	err := store.ImportMappings(r.Context(), project, stubs, policy == "IGNORE", bundle.Options.DeleteOthers)
	switch {
	case errors.Is(err, storage.ErrAppNotFound):
		http.NotFound(w, r)
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "conflicting identity, name, route or managed project", 409)
	case errors.Is(err, models.ErrUnknownRateLimit):
		writeStorageError(w, err)
	case err != nil:
		http.Error(w, "cannot import mappings", 500)
	default:
		w.WriteHeader(http.StatusOK)
	}
}
