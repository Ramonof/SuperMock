package rest

import (
	"context"
	"net/http"
)

type recordingStatusReader interface {
	RecordingStatus(context.Context, int) (string, error)
}

func (s *Rest) wireRecordingStatus(w http.ResponseWriter, r *http.Request) {
	project, _, ok := mappingTarget(w, r)
	if !ok {
		return
	}
	if r.URL.RawQuery != "" {
		http.Error(w, "recording status takes no parameters", 400)
		return
	}
	store, ok := s.stubProvider.(recordingStatusReader)
	if !ok {
		http.Error(w, "recording unavailable", 503)
		return
	}
	status, err := store.RecordingStatus(r.Context(), project)
	if err != nil {
		http.Error(w, "cannot read recording status", 500)
		return
	}
	writeJSON(w, map[string]string{"status": status})
}
