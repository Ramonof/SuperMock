package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type scenarioManager interface {
	ListRestScenarios(context.Context, int) ([]models.ScenarioState, error)
	SetRestScenario(context.Context, int, string, string) error
	ResetRestScenarios(context.Context, int) error
}

type projectStateResetter interface {
	ResetProjectState(context.Context, int) error
}

func (s *Rest) ManageRestScenarios(w http.ResponseWriter, r *http.Request) {
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err == nil && project > 0 && r.URL.RawQuery == "view=settings" && strings.HasSuffix(r.URL.Path, "/scenarios") {
		s.manageStateSettings(w, r, project)
		return
	}
	resetProject := r.URL.RawQuery == "scope=project" && strings.HasSuffix(r.URL.Path, "/scenarios/reset") && (r.Method == http.MethodPost || r.Method == http.MethodOptions)
	if err != nil || project < 1 || (r.URL.RawQuery != "" && !resetProject) {
		http.Error(w, "expected a project ID and no query parameters", 400)
		return
	}
	store, ok := s.stubProvider.(scenarioManager)
	if !ok {
		http.Error(w, "scenario storage unavailable", 500)
		return
	}
	switch r.Method {
	case http.MethodOptions:
	case http.MethodGet:
		var result []models.ScenarioState
		result, err = store.ListRestScenarios(r.Context(), project)
		if err == nil {
			writeJSON(w, result)
			return
		}
	case http.MethodPut:
		var change struct {
			Name  string `json:"name"`
			State string `json:"state"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&change) != nil || dec.Decode(new(any)) != io.EOF || change.State == "" || (&models.ScenarioRule{Name: change.Name, Next: change.State}).Validate() != nil {
			http.Error(w, "expected a scenario name and state", 400)
			return
		}
		err = store.SetRestScenario(r.Context(), project, change.Name, change.State)
	case http.MethodPost:
		if _, err := io.ReadFull(r.Body, make([]byte, 1)); err != io.EOF {
			http.Error(w, "project reset requires an empty body", 400)
			return
		}
		if resetProject {
			resetter, ok := s.stubProvider.(projectStateResetter)
			if !ok {
				http.Error(w, "project state storage unavailable", 500)
				return
			}
			err = resetter.ResetProjectState(r.Context(), project)
		} else {
			err = store.ResetRestScenarios(r.Context(), project)
		}
	default:
		http.Error(w, "method not allowed", 405)
		return
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, "scenario not found", 404)
	case errors.Is(err, models.ErrUnknownScenarioState):
		http.Error(w, err.Error(), 400)
	case err != nil:
		http.Error(w, "failed to manage scenarios", 500)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
