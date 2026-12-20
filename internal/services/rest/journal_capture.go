package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type journalCaptureStore interface {
	JournalSettings(context.Context, int) (models.JournalSettings, error)
	UpdateJournalSettings(context.Context, int, models.JournalSettingsUpdate) (models.JournalSettings, error)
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
	var settings models.JournalSettings
	switch r.Method {
	case http.MethodGet:
		settings, err = store.JournalSettings(r.Context(), project)
	case http.MethodPut:
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		var update models.JournalSettingsUpdate
		if dec.Decode(&update) != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "expected a single journal settings object", http.StatusBadRequest)
			return
		}
		if err := update.Validate(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		settings, err = store.UpdateJournalSettings(r.Context(), project, update)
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

type journalCaptureKey struct{}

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

func (s *Rest) captureJournalData(r *http.Request, project int, target requestTarget) *http.Request {
	store, ok := s.stubProvider.(journalCaptureStore)
	if !ok {
		return r
	}
	settings, err := store.JournalSettings(r.Context(), project)
	if err != nil {
		return r
	}
	data := journalCapture{fields: settings.CaptureFields(r), recordResponses: settings.RecordResponses, responseBinary: settings.IncludeBinaryBodies}
	if settings.RecordResponses {
		data.output = journalOutput(r)
		if data.output != nil {
			data.output.enabled = true
		}
	}
	if settings.RecordExpressionOutput {
		data.expressions = &models.ExpressionDiagnostics{}
	}
	if settings.RecordWebhookTraffic {
		data.webhook = &settings
	}
	if settings.RecordOrigin {
		if data.fields == nil {
			data.fields = &models.JournalFields{}
		}
		authority, standardPort := requestAuthority(r)
		data.fields.Scheme = authority.Scheme
		if host, err := journalHostname(authority.Hostname()); err == nil {
			data.fields.Host = host
		}
		if port, err := strconv.ParseUint(effectivePort(authority, standardPort), 10, 16); err == nil {
			data.fields.Port = int(port)
		}
	}
	if settings.RecordURL && utf8.ValidString(target.full) && !strings.ContainsRune(target.full, 0) {
		if data.fields == nil {
			data.fields = &models.JournalFields{}
		}
		data.fields.URL = target.full
	}
	if settings.RecordBodies && r.Body != nil && r.Body != http.NoBody && r.ContentLength <= maxJournalBody {
		data.captureBody(r, settings.IncludeBinaryBodies)
	}
	if data.body == nil && data.binaryBody == nil && data.fields == nil && data.webhook == nil && data.expressions == nil && !data.recordResponses {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), journalCaptureKey{}, data))
}

// peekRequestBody preserves the full stream, including a read error or unread suffix.
func peekRequestBody(r *http.Request, limit int) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r.Body, int64(limit)+1))
	readers := []io.Reader{bytes.NewReader(data)}
	if err != nil {
		readers = append(readers, &replayError{err})
	}
	if err != nil || len(data) > limit {
		readers = append(readers, r.Body)
	}
	r.Body = replayBody{io.MultiReader(readers...), r.Body}
	if err == nil && len(data) > limit {
		return nil, &http.MaxBytesError{Limit: int64(limit)}
	}
	return data, err
}

func (c *journalCapture) captureBody(r *http.Request, includeBinary bool) {
	data, err := peekRequestBody(r, maxJournalBody)
	if err != nil || len(data) == 0 {
		return
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		if includeBinary {
			c.binaryBody = &data
		}
		return
	}
	body := string(data)
	c.body = &body
}

type journalCapture struct {
	output                          *journalWriter
	recordResponses, responseBinary bool
	expressions                     *models.ExpressionDiagnostics
	webhook                         *models.JournalSettings
	binaryBody                      *[]byte
	body                            *string
	fields                          *models.JournalFields
}

type capturedJournalLogger struct {
	requestLogger
	journalCapture
}

func (l capturedJournalLogger) RecordRestRequest(ctx context.Context, entry models.RestRequestLog) error {
	if l.expressions != nil && len(l.expressions.Outputs) > 0 {
		if l.fields == nil {
			l.fields = &models.JournalFields{}
		}
		l.fields.ExpressionDiagnostics = l.expressions
	}
	entry.BinaryBody = l.binaryBody
	entry.RequestBody, entry.RequestFields = l.body, l.fields
	return l.recordExchange(ctx, entry)
}

func (s *Rest) journalLogger(r *http.Request) (requestLogger, bool) {
	logger, ok := s.stubProvider.(requestLogger)
	if data, captured := r.Context().Value(journalCaptureKey{}).(journalCapture); ok && captured {
		logger = capturedJournalLogger{logger, data}
	}
	return logger, ok
}

// Preserve the selected mapping's annotations even if the mapping is later
// edited or deleted. This does not enable capture of any client-supplied data.
func withJournalStubMetadata(r *http.Request, stub models.RestStub) *http.Request {
	if stub.RequestConditions == nil || len(stub.RequestConditions.Metadata) == 0 {
		return r
	}
	data, _ := r.Context().Value(journalCaptureKey{}).(journalCapture)
	if data.fields == nil {
		data.fields = &models.JournalFields{}
	}
	data.fields.StubMetadata = stub.RequestConditions.Metadata
	return r.WithContext(context.WithValue(r.Context(), journalCaptureKey{}, data))
}
