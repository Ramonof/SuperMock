package rest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/google/uuid"
)

type recordingEvents interface {
	VisitRecordingEvents(context.Context, int, bool, []string, int64, func(models.WireJournalEntry, []byte) error) (string, error)
}

type snapshotInput struct {
	wireRecordingOptions
	Filters *struct {
		wireRequest
		SessionID       *string  `json:"sessionId,omitempty"`
		IDs             []string `json:"ids,omitempty"`
		AllowNonProxied bool     `json:"allowNonProxied,omitempty"`
	} `json:"filters,omitempty"`
}

// A session-scoped preview can use the same post-processing as stop. Its
// persistence and output format are always controlled by the snapshot call.
func (input *snapshotInput) inheritSession(active wireRecordingOptions) {
	if input.Repeats == nil {
		input.Repeats = active.Repeats
	}
	if input.Extract == nil {
		input.Extract = active.Extract
	}
	if input.Transformers == nil && input.Parameters == nil {
		input.Transformers, input.Parameters = active.Transformers, active.Parameters
	}
}

var errSnapshotSize = errors.New("recording snapshot exceeds 1000 mappings or 32 MiB")
var errSnapshotData = errors.New("cannot reconstruct recorded exchange")

func (s *Rest) snapshotWireRecording(w http.ResponseWriter, r *http.Request) {
	project, _, ok := mappingTarget(w, r)
	if !ok {
		return
	}
	var input snapshotInput
	if !recordingInput(w, r, &input) || !input.validOutput() {
		http.Error(w, "invalid recording snapshot", 400)
		return
	}
	var session int64
	var ids []string
	var all bool
	if f := input.Filters; f != nil {
		input.wireRecordingOptions.Filters = &f.wireRequest
		if f.SessionID != nil {
			n, err := strconv.ParseInt(*f.SessionID, 10, 64)
			if err != nil || n <= 0 || strconv.FormatInt(n, 10) != *f.SessionID {
				http.Error(w, "expected a positive sessionId string", 400)
				return
			}
			session = n
		}
		ids = f.IDs
		all = f.AllowNonProxied
		for _, id := range ids {
			if _, err := uuid.Parse(id); len(id) != 36 || err != nil {
				http.Error(w, "expected request UUIDs", 400)
				return
			}
		}
	}
	spec, err := input.compile()
	if err != nil {
		http.Error(w, "invalid snapshot filter or capture options", 400)
		return
	}
	store, ok := s.stubProvider.(recordingEvents)
	if !ok {
		http.Error(w, "recording journal unavailable", 503)
		return
	}
	var group []json.RawMessage
	size := 0
	stored, err := store.VisitRecordingEvents(r.Context(), project, all, ids, session, func(event models.WireJournalEntry, raw []byte) error {
		m, err := spec.snapshotMapping(project, event, raw)
		if err != nil {
			return errSnapshotData
		}
		if len(m) == 0 {
			return nil
		}
		size += len(m)
		if len(group) >= 1000 || size > 32<<20 {
			return errSnapshotSize
		}
		group = append(group, m)
		return nil
	})
	if errors.Is(err, errSnapshotSize) {
		http.Error(w, err.Error(), 413)
		return
	}
	if errors.Is(err, errSnapshotData) {
		http.Error(w, err.Error(), 422)
		return
	}
	if err != nil {
		recordingFailure(w, err)
		return
	}
	if session != 0 {
		var active storedRecordingOptions
		if err = json.Unmarshal([]byte(stored), &active); err != nil {
			recordingFailure(w, err)
			return
		}
		if active.WithExtensions != (s.recording.transform != nil) {
			http.Error(w, "recording extension configuration changed", http.StatusServiceUnavailable)
			return
		}
		input.inheritSession(active.wireRecordingOptions)
	}
	if !s.recording.checkTransformers(w, input.wireRecordingOptions) {
		return
	}
	batch := recordedBatch{project: project, request: r, options: input.wireRecordingOptions, transform: s.recording.transform}
	if !batch.persist() || len(group) == 0 {
		_, err = batch.plan(nil, group)
	} else {
		writer, ok := s.stubSaver.(recordingWriter)
		if !ok {
			http.Error(w, "mapping storage unavailable", 503)
			return
		}
		_, err = writer.ApplyRecordedMappings(r.Context(), project, func(current []models.RestStub) ([]models.RestStub, error) {
			return batch.plan(current, group)
		})
	}
	if err != nil {
		recordingFailure(w, err)
		return
	}
	batch.respond(w)
}

// Prefer the active buffer to the narrower opt-in journal representation.
// Never replay a request or render a live stub to invent an earlier response.
func (spec captureSpec) snapshotMapping(project int, event models.WireJournalEntry, raw []byte) (json.RawMessage, error) {
	var m wireMapping
	var body []byte
	if event.BinaryBody != nil {
		body = *event.BinaryBody
	} else if event.RequestBody != nil {
		body = []byte(*event.RequestBody)
	}
	fields := event.RequestFields
	full := event.Path
	req := &http.Request{Method: event.Method, Header: make(http.Header)}
	if fields != nil {
		if fields.URL != "" {
			full = fields.URL
		}
		if fields.Headers != nil {
			req.Header = recordingRequestHeaders(http.Header(fields.Headers))
		}
		req.Host = fields.Host
		req.RemoteAddr = fields.ClientIP
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &m); err != nil || m.Request == nil || m.Response == nil {
			return nil, errSnapshotData
		}
		full = string(m.Request.URL)
		for name, matcher := range m.Request.Headers {
			if len(req.Header.Values(name)) > 0 {
				continue
			}
			if matcher.EqualTo != nil {
				req.Header.Set(name, *matcher.EqualTo)
			}
			for _, item := range matcher.HasExactly {
				if item.EqualTo != nil {
					req.Header.Add(name, *item.EqualTo)
				}
			}
		}
	}
	u, err := url.ParseRequestURI(full)
	if err != nil || !strings.HasPrefix(full, "/") {
		return nil, errSnapshotData
	}
	req.URL, req.RequestURI = u, full
	target := requestTarget{path: u.EscapedPath(), full: full}
	if !spec.matches(req, target, body) {
		return nil, nil
	}
	if len(raw) == 0 {
		var headers http.Header
		var reply []byte
		if event.Response != nil {
			headers, reply = event.Response.Headers, event.Response.Body
		}
		stub, err := proxyRecordedStub(project, full, event.Method, body, event.Status, headers, reply)
		if err != nil {
			return nil, err
		}
		m, err = mappingFromStub(stub)
		if err != nil {
			return nil, err
		}
	} else if spec.body == nil {
		// The staged matcher is authoritative. The journal may omit the
		// original Content-Type or contain only part of the captured data.
		// Filters above still evaluate the available request body.
		body = nil
	}
	if err = spec.capture(&m, req, target, body); err != nil {
		return nil, err
	}
	return normalizeCapture(m, project)
}
