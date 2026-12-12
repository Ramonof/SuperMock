package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type journalCaptureStore interface {
	JournalBodyCapture(context.Context, int) (bool, error)
	SetJournalBodyCapture(context.Context, int, bool) error
}

func (s *Rest) ManageJournalCapture(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "invalid project", http.StatusBadRequest)
		return
	}
	store, ok := s.stubProvider.(journalCaptureStore)
	if !ok {
		http.Error(w, "journal settings unavailable", http.StatusInternalServerError)
		return
	}
	var settings struct {
		RecordBodies *bool `json:"recordBodies"`
	}
	switch r.Method {
	case http.MethodGet:
		var enabled bool
		enabled, err = store.JournalBodyCapture(r.Context(), project)
		settings.RecordBodies = &enabled
	case http.MethodPut:
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&settings) != nil || settings.RecordBodies == nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "expected a single recordBodies boolean", http.StatusBadRequest)
			return
		}
		err = store.SetJournalBodyCapture(r.Context(), project, *settings.RecordBodies)
	default:
		w.Header().Set("Allow", "GET, PUT, OPTIONS")
		http.Error(w, "unsupported method", http.StatusMethodNotAllowed)
		return
	}
	if err != nil {
		http.Error(w, "could not access journal settings", http.StatusInternalServerError)
		return
	}
	writeJSON(w, settings)
}

const maxJournalBody = 1 << 20

type capturedBodyKey struct{}

type replayBody struct {
	io.Reader
	io.Closer
}

// A read error encountered by recording still belongs to the mock handler.
type replayError struct{ err error }

func (r *replayError) Read([]byte) (int, error) {
	err := r.err
	r.err = io.EOF
	return 0, err
}

func (s *Rest) captureJournalBody(r *http.Request, project int) *http.Request {
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength > maxJournalBody {
		return r
	}
	store, ok := s.stubProvider.(journalCaptureStore)
	if !ok {
		return r
	}
	if enabled, err := store.JournalBodyCapture(r.Context(), project); err != nil || !enabled {
		return r
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxJournalBody+1))
	readers := []io.Reader{bytes.NewReader(data)}
	if err != nil {
		readers = append(readers, &replayError{err})
	}
	if err != nil || len(data) > maxJournalBody {
		readers = append(readers, r.Body)
	}
	r.Body = replayBody{io.MultiReader(readers...), r.Body}
	if err != nil || len(data) == 0 || len(data) > maxJournalBody || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), capturedBodyKey{}, string(data)))
}

type journalBodyLogger struct {
	requestLogger
	body string
}

func (l journalBodyLogger) RecordRestRequest(ctx context.Context, entry models.RestRequestLog) error {
	entry.RequestBody = &l.body
	return l.requestLogger.RecordRestRequest(ctx, entry)
}

func (s *Rest) journalLogger(r *http.Request) (requestLogger, bool) {
	logger, ok := s.stubProvider.(requestLogger)
	if body, captured := r.Context().Value(capturedBodyKey{}).(string); ok && captured {
		logger = journalBodyLogger{logger, body}
	}
	return logger, ok
}
