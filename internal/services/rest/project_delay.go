package rest

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type projectDelayStore interface {
	ProjectDelay(context.Context, int) (models.DelayDistribution, error)
	PutProjectDelay(context.Context, int, models.DelayDistribution) error
}

func (s *Rest) ManageProjectDelay(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "invalid project", 400)
		return
	}
	store, ok := s.stubProvider.(projectDelayStore)
	if !ok {
		http.Error(w, "delay storage unavailable", 500)
		return
	}
	var settings struct {
		Distribution *models.DelayDistribution `json:"delayDistribution"`
	}
	switch r.Method {
	case http.MethodGet:
		var d models.DelayDistribution
		d, err = store.ProjectDelay(r.Context(), project)
		settings.Distribution = &d
	case http.MethodPut:
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&settings); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if settings.Distribution == nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "expected a single delayDistribution object", 400)
			return
		}
		err = store.PutProjectDelay(r.Context(), project, *settings.Distribution)
	default:
		w.Header().Set("Allow", "GET, PUT, OPTIONS")
		http.Error(w, "unsupported method", 405)
		return
	}
	if err != nil {
		http.Error(w, "could not access project response delay", 500)
		return
	}
	writeJSON(w, settings)
}

func waitForResponseDelay(ctx context.Context, ms int) bool {
	if ms == 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}
