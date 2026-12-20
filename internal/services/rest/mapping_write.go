package rest

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/google/uuid"
)

// Use a pointer to distinguish an omitted persistence flag from an explicit
// request for temporary storage. All project mappings are durable.
type mappingInput struct {
	wireMapping
	Persistent *bool `json:"persistent"`
}

func decodeMappingBody(w http.ResponseWriter, r *http.Request, input any) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, wireProjectLimit))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			http.Error(w, "mapping exceeds 20 MiB", 413)
		} else {
			http.Error(w, "cannot read mapping", 400)
		}
		return false
	}
	keys := json.NewDecoder(bytes.NewReader(raw))
	keys.UseNumber()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if !utf8.Valid(raw) || !json.Valid(raw) || !uniquePattern(keys, 0) || dec.Decode(input) != nil {
		http.Error(w, "expected WireMock JSON with unique fields", 400)
		return false
	}
	return true
}

func readMapping(w http.ResponseWriter, r *http.Request) (wireMapping, bool) {
	var input mappingInput
	if !decodeMappingBody(w, r, &input) {
		return wireMapping{}, false
	}
	if input.Persistent != nil && !*input.Persistent {
		http.Error(w, "temporary mappings are not supported", 400)
		return wireMapping{}, false
	}
	return input.wireMapping, true
}

func (s *Rest) CreateMapping(w http.ResponseWriter, r *http.Request) {
	project, _, ok := mappingTarget(w, r)
	if !ok {
		return
	}
	if r.URL.RawQuery != "" {
		http.Error(w, "unexpected query parameters", 400)
		return
	}
	m, ok := readMapping(w, r)
	if !ok {
		return
	}
	id, ok := mappingUUID(m)
	if !ok {
		http.Error(w, "id and uuid must refer to the same UUID", 400)
		return
	}
	s.saveMapping(w, r, m, models.RestStub{ProjectId: project, MappingUUID: id})
}

func mappingUUID(m wireMapping) (string, bool) {
	var id string
	for _, key := range []string{m.ID, m.UUID} {
		if key == "" {
			continue
		}
		parsed, err := uuid.Parse(key)
		if len(key) != 36 || err != nil || (id != "" && parsed.String() != id) {
			return "", false
		}
		id = parsed.String()
	}
	if id == "" {
		id = uuid.NewString()
	}
	return id, true
}

func (s *Rest) saveMapping(w http.ResponseWriter, r *http.Request, m wireMapping, target models.RestStub) {
	stub, err := m.stub(target.ProjectId)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if err = s.checkStoredOrigins(stub.ProjectId, stub); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	stub.ID, stub.MappingUUID = target.ID, target.MappingUUID
	// Validate the response representation before committing the write.
	if _, err = mappingFromStub(stub); err != nil {
		http.Error(w, err.Error(), 422)
		return
	}
	saved, err := s.writeContractStub(r.Context(), stub, target.ID != 0)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
		return
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "a mapping with this UUID, name or route already exists", 409)
		return
	case errors.Is(err, errPrototype), errors.Is(err, models.ErrUnknownRateLimit):
		writeStorageError(w, err)
		return
	case err != nil:
		http.Error(w, "cannot save mapping", 500)
		return
	}
	result, err := identifiedMapping(r, saved)
	if err != nil {
		http.Error(w, "cannot encode saved mapping", 500)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if target.ID == 0 {
		w.Header().Set("Location", r.URL.Path+"/"+result.ID)
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, result)
}

func (s *Rest) UpdateMapping(w http.ResponseWriter, r *http.Request) {
	project, key, ok := mappingTarget(w, r)
	if !ok {
		return
	}
	m, ok := readMapping(w, r)
	if !ok {
		return
	}
	store, ok := s.stubProvider.(mappingReader)
	if !ok {
		http.Error(w, "mapping storage unavailable", 500)
		return
	}
	target, err := store.MappingByKey(r.Context(), project, key)
	if err != nil {
		mappingReadError(w, r, err)
		return
	}
	for _, raw := range []string{m.ID, m.UUID} {
		if raw == "" {
			continue
		}
		id, valid := mappingKey(raw)
		if !valid || id != target.MappingUUID && id != strconv.Itoa(target.ID) {
			http.Error(w, "mapping ID differs from the requested stub", 400)
			return
		}
	}
	s.saveMapping(w, r, m, target)
}
