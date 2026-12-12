package rest

import (
	"context"
	"encoding/json"
	"io"
	"math/rand"
	"net/http"
	"strconv"
	"time"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type chaosStore interface {
	ChaosSettings(context.Context, int) (models.ChaosSettings, error)
	PutChaosSettings(context.Context, int, models.ChaosSettings) error
}

func (s *Rest) ManageChaos(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "invalid project", 400)
		return
	}
	store, ok := s.stubProvider.(chaosStore)
	if !ok {
		http.Error(w, "chaos storage unavailable", 500)
		return
	}
	switch r.Method {
	case http.MethodGet:
		settings, err := store.ChaosSettings(r.Context(), project)
		if err != nil {
			http.Error(w, "cannot read chaos settings", 500)
			return
		}
		writeJSON(w, settings)
	case http.MethodPut:
		var settings *models.ChaosSettings
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&settings); err != nil || settings == nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "expected a single chaos settings object", 400)
			return
		}
		if err := settings.Validate(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if err := store.PutChaosSettings(r.Context(), project, *settings); err != nil {
			http.Error(w, "cannot save chaos settings", 500)
			return
		}
		writeJSON(w, settings)
	default:
		w.Header().Set("Allow", "GET, PUT, OPTIONS")
		http.Error(w, "unsupported method", 405)
	}
}

// Draw the occurrence and the mode independently. Enabling extra status codes
// changes the distribution within HTTP errors, not the weight of this mode.
func chooseChaos(s models.ChaosSettings, sample func() float64, pick func(int) int) models.ChaosMode {
	if !s.Enabled || s.Percentage <= 0 || len(s.Modes) == 0 || sample()*100 >= s.Percentage {
		return ""
	}
	return s.Modes[pick(len(s.Modes))]
}

// Intercept public mock traffic before matching or advancing scenario state.
// A delay resumes normal dispatch unless the client has cancelled the call.
func (s *Rest) applyChaos(w http.ResponseWriter, r *http.Request, project int, path string) bool {
	store, ok := s.stubProvider.(chaosStore)
	if !ok {
		return false
	}
	settings, err := store.ChaosSettings(r.Context(), project)
	if err != nil {
		http.Error(w, "cannot read chaos settings", 500)
		return true
	}
	mode := chooseChaos(settings, rand.Float64, rand.Intn)
	response := &responseStatusWriter{ResponseWriter: w}
	abortStream := false
	switch mode {
	case models.ChaosClose:
		abortStream = sendResponseFault(response, models.EmptyResponse)
	case models.ChaosReset:
		abortStream = sendResponseFault(response, models.ConnectionReset)
	case models.ChaosInvalid:
		abortStream = sendResponseFault(response, invalidHTTPHeaders)
	case models.ChaosStatus:
		code := settings.Statuses[rand.Intn(len(settings.Statuses))]
		http.Error(response, "Simulated HTTP error", code)
	case models.ChaosDelay:
		timer := time.NewTimer(time.Duration(settings.DelayMs) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-timer.C:
			return false
		case <-r.Context().Done():
			return true
		}
	default:
		return false
	}
	if logger, ok := s.stubProvider.(requestLogger); ok {
		// Closing the transport can cancel the request before its journal write.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Second)
		defer cancel()
		_ = logger.RecordRestRequest(ctx, models.RestRequestLog{ProjectID: project, Method: r.Method, Path: path, Status: response.finalStatus()})
	}
	if abortStream {
		panic(http.ErrAbortHandler)
	}
	return true
}
