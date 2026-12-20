package rest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecordingTransformersValidateWholeBatch(t *testing.T) {
	const row = `{"request":{"method":"GET","url":"/x"},"response":{"status":201,"body":"aa"}}`
	for _, bad := range []string{`{"proxyBaseUrl":"https://example.org"}`, `{"transformers":["response-template"]}`, `{"body":"ok","body":"oops"}`, `{"bodyFileName":"local"}`, `{"status":900}`, `{"unsupported":1}`} {
		input := []json.RawMessage{json.RawMessage(row), json.RawMessage(`{"request":{"url":"/y"},"response":` + bad + "}")}
		if got, err := validateTransformedCaptures(4, input); err == nil || got != nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	n := bodyThreshold(2)
	no := false
	b := recordedBatch{request: httptest.NewRequest("POST", "/", nil), project: 4, options: wireRecordingOptions{Extract: &extractBodyCriteria{Text: &n}, Repeats: &no}}
	b.transform = func(ctx context.Context, names []string, p map[string]json.RawMessage, in []json.RawMessage) ([]json.RawMessage, error) {
		if len(in) != 2 {
			t.Fatal("deduplicated before transforming")
		}
		return []json.RawMessage{json.RawMessage(strings.Replace(row, "aa", "large", 1)), in[1]}, nil
	}
	rows, err := b.plan(nil, []json.RawMessage{json.RawMessage(row), json.RawMessage(row)})
	if err != nil || len(rows) != 1 || rows[0].ResponseBody != "large" || recordedFileName(rows[0]) == "" {
		t.Fatal(rows, err)
	}
	b.transform = func(context.Context, []string, map[string]json.RawMessage, []json.RawMessage) ([]json.RawMessage, error) {
		return nil, errors.New("sensitive")
	}
	if _, err := b.plan(nil, []json.RawMessage{json.RawMessage(row)}); err != errRecordingTransformer {
		t.Fatal(err)
	}
}

func TestRecordingExtensionsOperatorConfig(t *testing.T) {
	t.Setenv("SUPERMOCK_RECORDING_WIREMOCK_JAR", "relative.jar")
	t.Setenv("SUPERMOCK_RECORDING_EXTENSIONS", "")
	rec := httptest.NewRecorder()
	if loadRecordingConfig(nil).checkTransformers(rec, wireRecordingOptions{}) || rec.Code != 503 {
		t.Fatal(rec.Code)
	}
	t.Setenv("SUPERMOCK_RECORDING_WIREMOCK_JAR", "")
	rec = httptest.NewRecorder()
	if !loadRecordingConfig(nil).checkTransformers(rec, wireRecordingOptions{Transformers: []string{"unknown"}}) || rec.Header().Get("X-SuperMock-Recording-Transformers") != "disabled" {
		t.Fatal(rec)
	}
}
