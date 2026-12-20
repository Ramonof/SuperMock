package rest

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type wireFailure struct {
	Enabled bool `json:"enabled"`
}
type wireHTTPError struct {
	Status int `json:"status"`
}
type wireChaos struct {
	Enabled    bool        `json:"enabled"`
	Percentage float64     `json:"percentageFailures"`
	Close      wireFailure `json:"socketClose"`
	Reset      wireFailure `json:"socketReset"`
	Invalid    wireFailure `json:"invalidHttp"`
	Delay      struct {
		Enabled bool `json:"enabled"`
		Millis  int  `json:"durationMillis"`
	} `json:"longDelay"`
	Errors []wireHTTPError `json:"httpErrors"`
}

func (c wireChaos) settings() models.ChaosSettings {
	v := models.ChaosSettings{Enabled: c.Enabled, Percentage: c.Percentage, DelayMs: c.Delay.Millis, Modes: []models.ChaosMode{}, Statuses: []int{}}
	if c.Close.Enabled {
		v.Modes = append(v.Modes, models.ChaosClose)
	}
	if c.Reset.Enabled {
		v.Modes = append(v.Modes, models.ChaosReset)
	}
	if c.Invalid.Enabled {
		v.Modes = append(v.Modes, models.ChaosInvalid)
	}
	if c.Delay.Enabled {
		v.Modes = append(v.Modes, models.ChaosDelay)
	}
	if len(c.Errors) > 0 {
		v.Modes = append(v.Modes, models.ChaosStatus)
		for _, e := range c.Errors {
			v.Statuses = append(v.Statuses, e.Status)
		}
	}
	return v
}

func asWireChaos(v models.ChaosSettings) wireChaos {
	c := wireChaos{Enabled: v.Enabled, Percentage: v.Percentage, Errors: []wireHTTPError{}}
	c.Close.Enabled = slices.Contains(v.Modes, models.ChaosClose)
	c.Reset.Enabled = slices.Contains(v.Modes, models.ChaosReset)
	c.Invalid.Enabled = slices.Contains(v.Modes, models.ChaosInvalid)
	c.Delay.Enabled = slices.Contains(v.Modes, models.ChaosDelay)
	c.Delay.Millis = v.DelayMs
	// Cloud has no independent toggle for HTTP failures. Never activate
	// dormant status codes when a client writes the GET result back.
	if slices.Contains(v.Modes, models.ChaosStatus) {
		for _, status := range v.Statuses {
			c.Errors = append(c.Errors, wireHTTPError{Status: status})
		}
	}
	return c
}

func (s *Rest) wireChaosSettings(w http.ResponseWriter, r *http.Request) {
	project, _ := strconv.Atoi(mux.Vars(r)["project_id"])
	store, ok := s.stubProvider.(chaosStore)
	if !ok {
		http.Error(w, "chaos storage unavailable", 500)
		return
	}
	var settings models.ChaosSettings
	var err error
	if r.Method == http.MethodGet {
		settings, err = store.ChaosSettings(r.Context(), project)
	} else {
		var body struct {
			Chaos *wireChaos `json:"chaos"`
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil || body.Chaos == nil {
			http.Error(w, "expected a chaos object", 400)
			return
		}
		settings = body.Chaos.settings()
		if err := settings.Validate(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		err = store.PutChaosSettings(r.Context(), project, settings)
	}
	if err != nil {
		http.Error(w, "cannot access project chaos settings", 500)
		return
	}
	writeJSON(w, map[string]wireChaos{"chaos": asWireChaos(settings)})
}
