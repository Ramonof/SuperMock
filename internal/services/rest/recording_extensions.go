package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"unicode/utf8"

	"SuperStub/internal/runnerext/jvm"
)

type recordingTransform func(context.Context, []string, map[string]json.RawMessage, []json.RawMessage) ([]json.RawMessage, error)

var errRecordingTransformer = errors.New("invalid transformed recording")

func loadRecordingTransformers() (recordingTransform, error) {
	jar, dir := os.Getenv("SUPERMOCK_RECORDING_WIREMOCK_JAR"), os.Getenv("SUPERMOCK_RECORDING_EXTENSIONS")
	if jar == "" && dir == "" {
		return nil, nil
	}
	if !filepath.IsAbs(jar) || !filepath.IsAbs(dir) {
		return nil, errors.New("recording extensions require absolute paths to both the standalone JAR and extension directory")
	}
	cfg, err := jvm.Discover(jar, dir)
	if err != nil {
		return nil, err
	}
	return cfg.Transform, nil
}

func (c recordingConfig) checkTransformers(w http.ResponseWriter, options wireRecordingOptions) bool {
	if c.transformErr != nil {
		http.Error(w, "recording extensions unavailable", http.StatusServiceUnavailable)
		return false
	}
	// Like WireMock, run only registered transformers. Signal the absence of
	// a registry explicitly so clients can detect an unconfigured instance.
	if c.transform == nil && len(options.Transformers) > 0 {
		w.Header().Set("X-SuperMock-Recording-Transformers", "disabled")
	}
	return true
}

// Validate the entire result before any changes, using the same constraints
// as ordinary static recordings. Never accept a new outbound destination.
func validateTransformedCaptures(project int, group []json.RawMessage) ([]json.RawMessage, error) {
	out := make([]json.RawMessage, len(group))
	remaining := 32 << 20
	for i, raw := range group {
		var m wireMapping
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if !utf8.Valid(raw) || !json.Valid(raw) || !uniquePattern(json.NewDecoder(bytes.NewReader(raw)), 0) || decoder.Decode(&m) != nil || m.Response == nil || m.Response.Base != nil || m.Response.FileName != nil {
			return nil, errRecordingTransformer
		}
		m.ID, m.UUID, m.Persistent = "", "", nil
		row, err := normalizeCapture(m, project)
		if err != nil || len(row) > remaining {
			return nil, errRecordingTransformer
		}
		remaining -= len(row)
		out[i] = row
	}
	return out, nil
}
