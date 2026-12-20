package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/recording"
	"SuperStub/internal/storage"
	"github.com/google/uuid"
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

type wireRecorder interface {
	ProxyRecording(context.Context, int) (models.ProxyRecording, error)
	StartWireRecording(context.Context, int, string, string) error
	StageWireCapture(context.Context, int, int64, []byte, models.RestRequestLog, *models.JournalResponse) error
	FinishWireRecording(context.Context, int, int64, bool, func([]models.RestStub, []json.RawMessage) ([]models.RestStub, error)) error
}

type wireRecordingOptions struct {
	Transformers   []string                        `json:"transformers,omitempty"`
	Parameters     map[string]json.RawMessage      `json:"transformerParameters,omitempty"`
	Extract        *extractBodyCriteria            `json:"extractBodyCriteria,omitempty"`
	AllHeaders     bool                            `json:"captureAllHeaders,omitempty"`
	ExcludeHeaders []string                        `json:"excludeHeaders,omitempty"`
	OutputFormat   string                          `json:"outputFormat,omitempty"`
	Body           *models.RecordingBodyPattern    `json:"requestBodyPattern,omitempty"`
	Filters        *wireRequest                    `json:"filters,omitempty"`
	Headers        map[string]captureHeaderOptions `json:"captureHeaders,omitempty"`
	Persist        *bool                           `json:"persist,omitempty"`
	Repeats        *bool                           `json:"repeatsAsScenarios,omitempty"`
}

// Keep server configuration out of the client-supplied options. An active
// session must not silently lose its transformers if another node stops it.
type storedRecordingOptions struct {
	wireRecordingOptions
	WithExtensions bool `json:"withExtensions,omitempty"`
}

func recordingInput(w http.ResponseWriter, r *http.Request, input any) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil || input != nil && r.URL.RawQuery != "" {
		return false
	}
	if input == nil {
		return len(bytes.TrimSpace(raw)) == 0
	}
	check := json.NewDecoder(bytes.NewReader(raw))
	check.UseNumber()
	if !json.Valid(raw) || !utf8.Valid(raw) || !uniqueJSONValue(check, 0, false) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(input) == nil
}

func recordingFailure(w http.ResponseWriter, err error) {
	if errors.Is(err, errRecordingTransformer) {
		http.Error(w, "cannot transform recorded mappings", http.StatusUnprocessableEntity)
		return
	}
	if errors.Is(err, storage.ErrConflict) {
		http.Error(w, "recording session or mappings conflict", 409)
		return
	}
	http.Error(w, "could not complete recording operation", 500)
}

func (s *Rest) startWireRecording(w http.ResponseWriter, r *http.Request) {
	project, _, ok := mappingTarget(w, r)
	if !ok {
		return
	}
	var input struct {
		Target string `json:"targetBaseUrl"`
		wireRecordingOptions
	}
	if !recordingInput(w, r, &input) || len(input.Target) > 8192 {
		http.Error(w, "invalid recording options", 400)
		return
	}
	if _, err := input.compile(); err != nil || !input.validOutput() {
		http.Error(w, "invalid recording filter or capture options", 400)
		return
	}
	u, err := url.Parse(input.Target)
	if err != nil || !validRecordingURL(u) {
		http.Error(w, "expected an HTTP(S) targetBaseUrl", 400)
		return
	}
	if !s.recording.checkTransformers(w, input.wireRecordingOptions) {
		return
	}
	if !s.recording.origins[recordingOrigin(u)] {
		http.Error(w, "recording origin is not configured", 403)
		return
	}
	store, ok := s.stubProvider.(wireRecorder)
	if !ok || s.recording.tlsErr != nil {
		http.Error(w, "recording unavailable", 503)
		return
	}
	options, err := json.Marshal(storedRecordingOptions{wireRecordingOptions: input.wireRecordingOptions, WithExtensions: s.recording.transform != nil})
	if err != nil || len(options) > 65536 {
		http.Error(w, "invalid recording options", 400)
		return
	}
	if err = store.StartWireRecording(r.Context(), project, u.String(), string(options)); err != nil {
		recordingFailure(w, err)
		return
	}
	w.WriteHeader(200)
}

func (s *Rest) stageWireCapture(r *http.Request, target requestTarget, body []byte, project int, session models.ProxyRecording, stub models.RestStub) (string, error) {
	var opts wireRecordingOptions
	if err := json.Unmarshal([]byte(session.WireOptions), &opts); err != nil {
		return "", err
	}
	spec, err := opts.compile()
	if err != nil {
		return "", err
	}
	req := r.Clone(r.Context())
	req.URL.Path, _ = url.PathUnescape(target.path)
	req.URL.RawPath, req.RequestURI = target.path, target.full
	req.Header = recordingRequestHeaders(r.Header)
	if !spec.matches(req, target, body) {
		return "discarded", nil
	}
	store, ok := s.stubProvider.(wireRecorder)
	if !ok {
		return "", errors.New("recording unavailable")
	}
	m, err := mappingFromStub(stub)
	if err != nil {
		return "", err
	}
	if err = spec.capture(&m, req, target, body); err != nil {
		return "", err
	}
	raw, err := normalizeCapture(m, project)
	if err != nil {
		return "", err
	}
	data, _ := r.Context().Value(journalCaptureKey{}).(journalCapture)
	entry := models.RestRequestLog{ProjectID: project, Method: r.Method, Path: target.path, Status: stub.ResponseStatus,
		RequestFields: data.fields, RequestBody: data.body, BinaryBody: data.binaryBody}
	return "staged", store.StageWireCapture(r.Context(), project, session.ID, raw, entry, data.recordedProxyResponse(stub))
}

func (s *Rest) stopWireRecording(w http.ResponseWriter, r *http.Request) {
	project, _, ok := mappingTarget(w, r)
	if !ok {
		return
	}
	var expected int64
	if r.URL.RawQuery != "" {
		params, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(params) != 1 || len(params["sessionId"]) != 1 {
			http.Error(w, "invalid sessionId", 400)
			return
		}
		expected, err = strconv.ParseInt(params.Get("sessionId"), 10, 64)
		if err != nil || expected < 1 {
			http.Error(w, "invalid sessionId", 400)
			return
		}
	}
	if !recordingInput(w, r, nil) {
		http.Error(w, "stop takes no body", 400)
		return
	}
	store, ok := s.stubProvider.(wireRecorder)
	if !ok {
		http.Error(w, "recording unavailable", 503)
		return
	}
	session, err := store.ProxyRecording(r.Context(), project)
	if err != nil {
		recordingFailure(w, err)
		return
	}
	if session.WireOptions == "" || expected != 0 && expected != session.ID {
		recordingFailure(w, storage.ErrConflict)
		return
	}
	var stored storedRecordingOptions
	if err = json.Unmarshal([]byte(session.WireOptions), &stored); err != nil {
		recordingFailure(w, err)
		return
	}
	if stored.WithExtensions != (s.recording.transform != nil) {
		http.Error(w, "recording extension configuration changed", http.StatusServiceUnavailable)
		return
	}
	opts := stored.wireRecordingOptions
	if !s.recording.checkTransformers(w, opts) {
		return
	}
	batch := recordedBatch{request: r, project: project, options: opts, transform: s.recording.transform}
	err = store.FinishWireRecording(r.Context(), project, session.ID, batch.persist(), batch.plan)
	if err != nil {
		recordingFailure(w, err)
		return
	}
	batch.respond(w)
}

func (b *recordedBatch) respond(w http.ResponseWriter) {
	if b.options.OutputFormat == "IDS" {
		ids := make([]string, len(b.output))
		for i, m := range b.output {
			ids[i] = m.UUID
		}
		writeJSON(w, map[string]any{"ids": ids})
		return
	}
	writeJSON(w, map[string]any{"mappings": b.output})
}

type recordedBatch struct {
	transform recordingTransform
	request   *http.Request
	project   int
	options   wireRecordingOptions
	output    []wireMapping
}

func (b *recordedBatch) persist() bool { return b.options.Persist == nil || *b.options.Persist }

// Resolve duplicates within this session first, so previous project mappings
// cannot consume a recorded request. Assign the response UUIDs before commit.
func (b *recordedBatch) plan(current []models.RestStub, group []json.RawMessage) ([]models.RestStub, error) {
	if b.transform != nil && len(group) > 0 {
		transformed, err := b.transform(b.request.Context(), b.options.Transformers, b.options.Parameters, group)
		if err != nil || len(transformed) != len(group) {
			return nil, errRecordingTransformer
		}
		group, err = validateTransformedCaptures(b.project, transformed)
		if err != nil {
			return nil, errRecordingTransformer
		}
	}
	policy := recording.CreateScenarios
	if b.options.Repeats != nil && !*b.options.Repeats {
		var unique recording.Bundle
		if _, err := unique.Merge(group, recording.Ignore, ""); err != nil {
			return nil, err
		}
		group = unique.Mappings
		policy = recording.CreateNew
	}
	changes, err := planCaptures(current, b.project, group, policy, uuid.NewString())
	if err != nil {
		return nil, err
	}
	b.output = make([]wireMapping, 0, len(group))
	for i := range changes {
		row := &changes[i]
		if row.ID != 0 {
			continue
		}
		if rule := row.ScenarioRule(); rule != nil && rule.Required == "Started" && rule.Next == "" {
			row.RequestConditions.Scenario = nil
		}
		row.MappingUUID = uuid.NewString()
		row.MappingTemporary = !b.persist()
		if err := b.options.Extract.apply(row); err != nil {
			return nil, err
		}
		result, err := identifiedMapping(b.request, *row)
		if err != nil {
			return nil, err
		}
		b.output = append(b.output, result)
	}
	return changes, nil
}

func (o wireRecordingOptions) validOutput() bool {
	return o.OutputFormat == "" || o.OutputFormat == "FULL" || o.OutputFormat == "IDS"
}
