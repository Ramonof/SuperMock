package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"

	"SuperStub/internal/domain/models"
)

// WireStubJSON adds the stable local ID for clients targeting a single stub.
// Project snapshots deliberately omit it so they remain portable.
func WireStubJSON(s models.RestStub) (json.RawMessage, error) {
	mapping, err := mappingFromStub(s)
	if err != nil {
		return nil, err
	}
	mapping.ID = strconv.Itoa(s.ID)
	return json.Marshal(mapping)
}

// ParseWireStub uses the same validation as the management import endpoint.
// A bundle cannot replace a single stub, even when it holds only one mapping.
func ParseWireStub(data []byte, project, id int) (models.RestStub, error) {
	var m wireMapping
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if !json.Valid(data) || dec.Decode(&m) != nil {
		return models.RestStub{}, errors.New("expected one WireMock mapping")
	}
	for _, key := range []string{m.ID, m.UUID} {
		if key != "" && key != strconv.Itoa(id) {
			return models.RestStub{}, errors.New("mapping ID differs from stubId")
		}
	}
	s, err := m.stub(project)
	s.ID = id
	return s, err
}
