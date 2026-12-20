package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

const mappingsPath = "/{scope:projects|mock-apis}/{project_id}/mappings"
const mappingPath = mappingsPath + "/{mapping_id}"

func (s *Rest) RegisterMappings(api *mux.Router, auth utils.ProjectAuthorizer) {
	s.registerWireJournal(api, auth)
	registerAssistant(api, auth)
	api.Handle("/{scope:projects|mock-apis}/{project_id}/files/{filename}", utils.ProjectAccess(auth, http.HandlerFunc(s.readRecordingFile))).Methods("GET", "HEAD", "OPTIONS")
	s.registerImportJobs(api, auth)
	api.Handle(mappingsPath+"/remove-by-metadata", utils.ProjectAccess(auth, http.HandlerFunc(s.RemoveMappingsByMetadata))).Methods("POST", "OPTIONS")
	api.Handle(mappingsPath+"/find-by-metadata", utils.ProjectReadAccess(auth, http.HandlerFunc(s.FindMappingsByMetadata))).Methods("POST", "OPTIONS")
	api.Handle(mappingPath, utils.ProjectAccess(auth, http.HandlerFunc(s.DeleteMapping))).Methods("DELETE")
	api.Handle(mappingsPath+"/remove", utils.ProjectAccess(auth, http.HandlerFunc(s.RemoveMappings))).Methods("POST")
	api.Handle(mappingsPath, utils.ProjectAccess(auth, http.HandlerFunc(s.DeleteAllMappings))).Methods("DELETE")
	api.Handle(mappingsPath+"/import", utils.ProjectAccess(auth, http.HandlerFunc(s.ImportMappings))).Methods("POST")
	api.Handle(mappingsPath+"/reset", utils.ProjectAccess(auth, http.HandlerFunc(s.ResetMappings))).Methods("POST")
	api.Handle(mappingsPath+"/save", utils.ProjectAccess(auth, http.HandlerFunc(s.SaveMappings))).Methods("POST")
	read := utils.ProjectAccess(auth, http.HandlerFunc(s.ReadMappings))
	api.Handle(mappingsPath, read).Methods("GET", "OPTIONS")
	api.Handle(mappingsPath, utils.ProjectAccess(auth, http.HandlerFunc(s.CreateMapping))).Methods("POST")
	api.Handle(mappingPath, read).Methods("GET", "OPTIONS")
	api.Handle(mappingPath, utils.ProjectAccess(auth, http.HandlerFunc(s.UpdateMapping))).Methods("PUT")
}

// Reject duplicate matcher fields, including nested keys. A second condition
// must never silently replace the first one on a removal request.
func uniquePattern(dec *json.Decoder, depth int) bool {
	return uniqueJSONValue(dec, depth, true)
}

func uniqueJSONValue(dec *json.Decoder, depth int, allowNull bool) bool {
	if depth > 128 {
		return false
	}
	token, err := dec.Token()
	if err != nil {
		return false
	}
	switch token {
	case nil:
		return allowNull
	case json.Delim('{'):
		seen := map[string]bool{}
		for dec.More() {
			key, err := dec.Token()
			name, ok := key.(string)
			if err != nil || !ok || seen[name] || !uniqueJSONValue(dec, depth+1, allowNull) {
				return false
			}
			seen[name] = true
		}
	case json.Delim('['):
		for dec.More() {
			if !uniqueJSONValue(dec, depth+1, allowNull) {
				return false
			}
		}
	default:
		return true
	}
	_, err = dec.Token()
	return err == nil
}

func readMetadataPattern(w http.ResponseWriter, r *http.Request) (int, models.BodyMatcher, bool) {
	var pattern models.BodyMatcher
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return 0, pattern, false
	}
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 || r.URL.RawQuery != "" {
		http.Error(w, "expected a project ID and a matcher in the request body", 400)
		return 0, pattern, false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			http.Error(w, "metadata matcher exceeds 1 MiB", 413)
		} else {
			http.Error(w, "cannot read metadata matcher", 400)
		}
		return 0, pattern, false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !utf8.Valid(raw) || !uniquePattern(dec, 0) || json.Unmarshal(raw, &pattern) != nil {
		http.Error(w, "expected one valid metadata matcher", 400)
		return 0, pattern, false
	}
	return project, pattern, true
}

func (s *Rest) FindMappingsByMetadata(w http.ResponseWriter, r *http.Request) {
	project, pattern, ok := readMetadataPattern(w, r)
	if !ok {
		return
	}
	stubs, err := s.stubProvider.Stubs(r.Context(), strconv.Itoa(project))
	if err != nil {
		http.Error(w, "cannot load stubs", 500)
		return
	}
	stubs = slices.Clone(stubs)
	sort.SliceStable(stubs, func(i, j int) bool { return stubs[i].ID < stubs[j].ID })
	mappings := make([]wireMapping, 0)
	for _, stub := range stubs {
		if r.Context().Err() != nil {
			return
		}
		var metadata models.StubMetadata
		if stub.RequestConditions != nil {
			metadata = stub.RequestConditions.Metadata
		}
		matched, err := metadata.Matches(pattern)
		if err != nil {
			http.Error(w, "cannot read stub metadata", 500)
			return
		}
		if !matched {
			continue
		}
		m, err := identifiedMapping(r, stub)
		if err != nil {
			http.Error(w, "matching stub cannot be exported as a WireMock mapping: "+err.Error(), 422)
			return
		}
		mappings = append(mappings, m)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"meta": map[string]int{"total": len(mappings)}, "mappings": mappings})
}

type mappingMetadataDeleter interface {
	DeleteStubsByMetadata(context.Context, int, models.BodyMatcher) (int64, error)
}

func (s *Rest) RemoveMappingsByMetadata(w http.ResponseWriter, r *http.Request) {
	project, pattern, ok := readMetadataPattern(w, r)
	if !ok {
		return
	}
	store, ok := s.stubDeleter.(mappingMetadataDeleter)
	if !ok {
		http.Error(w, "metadata removal unavailable", 500)
		return
	}
	n, err := store.DeleteStubsByMetadata(r.Context(), project, pattern)
	if errors.Is(err, storage.ErrAppNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "could not remove matching stubs", 500)
		return
	}
	writeJSON(w, map[string]int64{"deleted": n})
}
