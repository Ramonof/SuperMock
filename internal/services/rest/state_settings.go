package rest

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
)

type stateSettingsStore interface {
	DefaultStateContext(context.Context, int) (string, error)
	PutDefaultStateContext(context.Context, int, string) error
}

type stateSettings struct {
	DefaultContextExpression *string `json:"defaultContextExpression"`
}

func (s *Rest) manageStateSettings(w http.ResponseWriter, r *http.Request, project int) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	store, ok := s.stubProvider.(stateSettingsStore)
	if !ok {
		http.Error(w, "state settings unavailable", 500)
		return
	}
	var doc struct {
		State stateSettings `json:"state"`
	}
	var err error
	switch r.Method {
	case http.MethodGet:
		var source string
		source, err = store.DefaultStateContext(r.Context(), project)
		doc.State.DefaultContextExpression = &source
	case http.MethodPut:
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&doc) != nil || dec.Decode(new(any)) != io.EOF || doc.State.DefaultContextExpression == nil {
			http.Error(w, "expected state.defaultContextExpression", 400)
			return
		}
		source := *doc.State.DefaultContextExpression
		if len(source) > 8192 || !validStateText(source) || ValidateMessageTemplate(source) != nil {
			http.Error(w, "invalid default context template", 400)
			return
		}
		err = store.PutDefaultStateContext(r.Context(), project, source)
	default:
		http.Error(w, "expected GET or PUT", 405)
		return
	}
	if err != nil {
		http.Error(w, "could not access state settings", 500)
		return
	}
	writeJSON(w, doc)
}
