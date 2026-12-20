package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/recording"
	"SuperStub/internal/storage"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type recordingWriter interface {
	ApplyRecordedMappings(context.Context, int, func([]models.RestStub) ([]models.RestStub, error)) (int, error)
}

func (service *Rest) RecordWireMock(w http.ResponseWriter, r *http.Request) {
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	q := r.URL.Query()
	policy := recording.Policy(q.Get("duplicatePolicy"))
	session := q.Get("session")
	if err != nil || project < 1 || !policy.Valid() || len(q["duplicatePolicy"]) != 1 {
		http.Error(w, "expected project and duplicatePolicy", 400)
		return
	}
	if policy == recording.CreateScenarios {
		id, err := uuid.Parse(session)
		if err != nil || id == uuid.Nil || id.String() != session || len(q["session"]) != 1 {
			http.Error(w, "expected a recording session UUID", 400)
			return
		}
	}
	mappings, err := readWireImport(w, r)
	if err != nil || len(mappings) == 0 {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			http.Error(w, "recording too large", 413)
			return
		}
		http.Error(w, "expected recorded mappings", 400)
		return
	}
	group := make([]json.RawMessage, len(mappings))
	for i, m := range mappings {
		group[i], err = normalizeCapture(m, project)
		if err != nil {
			http.Error(w, fmt.Sprintf("recording %d: %v", i+1, err), 400)
			return
		}
	}
	writer, ok := service.stubSaver.(recordingWriter)
	if !ok {
		http.Error(w, "recording unavailable", 500)
		return
	}
	count, err := writer.ApplyRecordedMappings(r.Context(), project, func(current []models.RestStub) ([]models.RestStub, error) {
		return planCaptures(current, project, group, policy, session)
	})
	switch {
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "recording conflicts with existing or managed mappings", 409)
	case errors.Is(err, storage.ErrAppNotFound):
		http.NotFound(w, r)
	case err != nil:
		http.Error(w, "could not save recording", 500)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]int{"changed": count})
	}
}

// Use the same request representation on both sides of a database round trip.
func normalizeCapture(m wireMapping, project int) (json.RawMessage, error) {
	if m.ScenarioName != "" || m.RequiredState != "" || m.NewState != "" || len(m.Listeners) > 0 || len(m.Actions) > 0 || len(m.Metadata) > 0 || m.Request != nil && len(m.Request.CustomMatcher) > 0 || m.Response != nil && len(m.Response.Transformers) > 0 {
		return nil, errors.New("expected a static recording")
	}
	s, err := m.stub(project)
	if err != nil {
		return nil, err
	}
	req, err := wireRequestFromStub(s)
	if err != nil {
		return nil, err
	}
	m.Name, m.Request = s.Name, &req
	return json.Marshal(m)
}

// Keep non-portable matchers out of the comparison, but reserve their names.
// Existing response bodies are never needed to determine a duplicate.
func recordingSnapshot(s models.RestStub) (json.RawMessage, error) {
	m := wireMapping{Name: s.Name, Priority: s.Priority}
	c := s.RequestConditions
	if c == nil || (c.PreferredMedia == nil && c.OpenAPIValidBody == nil && c.OpenAPIRequestError == nil && c.Expression == nil && len(c.StateMatchers) == 0 && c.DataSource == nil) {
		if req, err := wireRequestFromStub(s); err == nil {
			m.Request = &req
		}
	}
	if rule := s.ScenarioRule(); rule != nil {
		m.ScenarioName, m.RequiredState, m.NewState = rule.Name, rule.Required, rule.Next
	}
	return json.Marshal(m)
}

func planCaptures(current []models.RestStub, project int, group []json.RawMessage, policy recording.Policy, session string) ([]models.RestStub, error) {
	bundle := recording.Bundle{Mappings: make([]json.RawMessage, len(current))}
	for i, s := range current {
		raw, err := recordingSnapshot(s)
		if err != nil {
			return nil, err
		}
		bundle.Mappings[i] = raw
	}
	changed, err := bundle.Merge(group, policy, session)
	if err != nil {
		return nil, storage.ErrConflict
	}
	changes := make([]models.RestStub, 0, len(changed))
	for i, raw := range bundle.Mappings {
		if !changed[i] {
			continue
		}
		var m wireMapping
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		if i >= len(current) {
			s, err := m.stub(project)
			if err != nil {
				return nil, storage.ErrConflict
			}
			changes = append(changes, s)
			continue
		}
		s := current[i]
		if policy == recording.Overwrite {
			// Protect scripts, templates and playback sequences. Preserve native
			// request conditions, webhooks, limits, priority and identity.
			steps, err := models.ParseResponseSteps(s.ResponseSequence)
			if err != nil || len(steps) > 0 || (s.Type != "text" && s.Type != "json" && s.Type != "base64") {
				return nil, storage.ErrConflict
			}
			next, err := m.stub(project)
			if err != nil {
				return nil, storage.ErrConflict
			}
			s.Type, s.ResponseBody, s.ResponseHeaders, s.ResponseStatus = next.Type, next.ResponseBody, next.ResponseHeaders, next.ResponseStatus
			s.ResponseDelayMs, s.DelayDistribution, s.ChunkedDelay, s.Fault = next.ResponseDelayMs, next.DelayDistribution, next.ChunkedDelay, next.Fault
		} else {
			s.Priority = m.Priority
			if old := s.ScenarioRule(); old != nil && old.Next != m.NewState {
				conditions, rule := *s.RequestConditions, *old
				rule.Next = m.NewState
				conditions.Scenario = &rule
				s.RequestConditions = &conditions
			}
		}
		if err := validateRestStub(s); err != nil {
			return nil, storage.ErrConflict
		}
		changes = append(changes, s)
	}
	return changes, nil
}
