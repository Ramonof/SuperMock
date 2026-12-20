package rest

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

const wireAPIPath = "/{scope:mock-apis}/{project_id}"

type wireProjectReader interface {
	GetByIdProject(context.Context, int) (models.Project, error)
}

func (s *Rest) RegisterWireSettings(api *mux.Router, auth utils.ProjectAuthorizer) {
	route := func(suffix string, handler http.HandlerFunc, methods ...string) {
		api.Handle(wireAPIPath+suffix, utils.ProjectAccess(auth, s.wireProject(handler))).Methods(append(methods, "OPTIONS")...)
	}
	certificate := wireSettingsRequest(64<<10, s.TemplateSigningSettings)
	api.Handle(wireAPIPath+"/settings/certificate", utils.AdminOnly(s.wireProject(certificate))).Methods("GET", "PUT", "OPTIONS")
	route("/recordings/start", s.startWireRecording, "POST")
	route("/recordings/stop", s.stopWireRecording, "POST")
	route("/recordings/snapshot", s.snapshotWireRecording, "POST")
	route("/recordings/status", s.wireRecordingStatus, "GET")
	route("/scenarios", s.wireScenarios, "GET")
	route("/request", s.testHTTPRequest, "POST")
	// Allow up to six encoded bytes per character of the 2 MiB document.
	route("/open-api", wireSettingsRequest((12<<20)+1024, s.wireContractDocument), "GET", "PUT")
	route("/settings/openapi", wireSettingsRequest(16<<10, s.wireOpenAPISettings), "GET", "PUT")
	limits := wireSettingsRequest(1<<20, s.ManageRateLimits)
	route("/settings/rateLimits", limits, "GET", "POST", "PUT")
	route("/settings/rateLimits/{name}", limits, "GET", "PUT", "DELETE")
	route("/settings/chaos", wireSettingsRequest(16<<10, s.wireChaosSettings), "GET", "PUT")
	route("/settings/delayDistribution", wireSettingsRequest(16<<10, s.ManageProjectDelay), "GET", "PUT")
	route("/settings/state", wireSettingsRequest(64<<10, s.wireStateSettings), "GET", "PUT")
	route("/scenarios/reset", s.resetWireState, "POST")
}

// Project administrators bypass membership checks. Still distinguish an
// absent project from a project whose settings have never been written.
func (s *Rest) wireProject(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		project, _, ok := mappingTarget(w, r)
		if !ok {
			return
		}
		store, ok := s.stubProvider.(wireProjectReader)
		if !ok {
			http.Error(w, "project storage unavailable", 500)
			return
		}
		if _, err := store.GetByIdProject(r.Context(), project); errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		} else if err != nil {
			http.Error(w, "cannot read project", 500)
			return
		}
		next(w, r)
	}
}

type wireScenarioReader interface {
	WireScenarios(context.Context, int, bool) ([]models.ScenarioState, []models.RestStub, error)
}

type wireScenario struct {
	Name           string        `json:"name"`
	State          string        `json:"state"`
	ID             string        `json:"id,omitempty"`
	PossibleStates []string      `json:"possibleStates,omitempty"`
	Mappings       []wireMapping `json:"mappings,omitempty"`
}

func (s *Rest) wireScenarios(w http.ResponseWriter, r *http.Request) {
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(params) > 1 || len(params) == 1 && len(params["detail"]) != 1 {
		http.Error(w, "expected one optional detail parameter", 400)
		return
	}
	summary := params.Get("detail") == "summary"
	project, _ := strconv.Atoi(mux.Vars(r)["project_id"])
	store, ok := s.stubProvider.(wireScenarioReader)
	if !ok {
		http.Error(w, "scenario storage unavailable", 500)
		return
	}
	states, stubs, err := store.WireScenarios(r.Context(), project, summary)
	if err != nil {
		http.Error(w, "cannot list scenarios", 500)
		return
	}
	results := make([]wireScenario, len(states))
	byName := make(map[string]*wireScenario, len(states))
	for i, state := range states {
		item := &results[i]
		item.Name, item.State = state.Name, state.State
		if !summary {
			// In SuperMock the scenario identity is the pair (project, name).
			item.ID = uuid.NewSHA1(uuid.NameSpaceURL, []byte("supermock:scenario/"+strconv.Itoa(project)+"/"+state.Name)).String()
			item.PossibleStates = state.PossibleStates
			byName[state.Name] = item
		}
	}
	for _, stub := range stubs {
		if r.Context().Err() != nil {
			return
		}
		m, err := identifiedMapping(r, stub)
		if err != nil {
			http.Error(w, err.Error(), 422)
			return
		}
		item := byName[m.ScenarioName]
		if item == nil {
			http.Error(w, "inconsistent scenario snapshot", 500)
			return
		}
		item.Mappings = append(item.Mappings, m)
	}
	writeJSON(w, map[string]any{"scenarios": results})
}

func (s *Rest) resetWireState(w http.ResponseWriter, r *http.Request) {
	if !emptyWireRequest(w, r) {
		return
	}
	project, _ := strconv.Atoi(mux.Vars(r)["project_id"])
	store, ok := s.stubProvider.(projectStateResetter)
	if !ok {
		http.Error(w, "state storage unavailable", 500)
		return
	}
	if err := store.ResetProjectState(r.Context(), project); err != nil {
		http.Error(w, "cannot reset state", 500)
		return
	}
	w.WriteHeader(200)
}

// Enforce the same input constraints across the Cloud settings routes
// before dispatching to the native project handlers.
func wireSettingsRequest(limit int64, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			http.Error(w, "unexpected settings query", 400)
			return
		}
		if r.Method == http.MethodPut || r.Method == http.MethodPost {
			raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "settings document too large", 413)
				return
			}
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber()
			if err != nil || !utf8.Valid(raw) || !json.Valid(raw) || !uniqueJSONValue(dec, 0, false) {
				http.Error(w, "expected a single settings document with unique fields and no nulls", 400)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
		} else if !emptyWireRequest(w, r) {
			return
		}
		next(w, r)
	}
}

func (s *Rest) wireStateSettings(w http.ResponseWriter, r *http.Request) {
	project, _ := strconv.Atoi(mux.Vars(r)["project_id"])
	s.manageStateSettings(w, r, project)
}
