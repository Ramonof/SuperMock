package rest

import (
	"encoding/json"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestWireRecordingSnapshotBodyOptions(t *testing.T) {
	source := `{"id":"Ab"}`
	event := models.WireJournalEntry{RestRequestLog: models.RestRequestLog{Method: "POST", Path: "/submit", Status: 200, RequestBody: &source}}
	staged := []byte(`{"request":{"url":"/submit","method":"POST","bodyPatterns":[{"equalTo":"{\"id\":\"Ab\"}","caseInsensitive":true}]},"response":{"body":"ok","status":200}}`)
	for _, tc := range []struct {
		options      string
		staged, body bool
		want         string
	}{
		{`{}`, true, true, `"caseInsensitive":true`},
		{`{"requestBodyPattern":{"matcher":"equalToJson"}}`, true, true, `"equalToJson"`},
		{`{"requestBodyPattern":{"matcher":"auto"}}`, true, true, `"equalTo":`},
		{`{"requestBodyPattern":{"matcher":"equalToJson"}}`, true, false, `"caseInsensitive":true`},
		{`{}`, false, true, `"equalTo":`},
	} {
		var options wireRecordingOptions
		if err := json.Unmarshal([]byte(tc.options), &options); err != nil {
			t.Fatal(err)
		}
		spec, err := options.compile()
		if err != nil {
			t.Fatal(err)
		}
		entry := event
		if !tc.body {
			entry.RequestBody = nil
		}
		var raw []byte
		if tc.staged {
			raw = staged
		}
		result, err := spec.snapshotMapping(1, entry, raw)
		if err != nil || !strings.Contains(string(result), tc.want) || (tc.want != `"caseInsensitive":true` && strings.Contains(string(result), "caseInsensitive")) {
			t.Error(tc, string(result), err)
		}
	}
}

func TestWireRecordingSnapshotSessionOptions(t *testing.T) {
	var active wireRecordingOptions
	if err := json.Unmarshal([]byte(`{"persist":false,"outputFormat":"IDS","extractBodyCriteria":{"textSizeThreshold":12},"repeatsAsScenarios":false,"transformers":["rename"],"transformerParameters":{"key":"value"}}`), &active); err != nil {
		t.Fatal(err)
	}
	var input snapshotInput
	input.inheritSession(active)
	if input.Persist != nil || input.OutputFormat != "" || input.Repeats == nil || *input.Repeats || input.Extract == nil || len(input.Transformers) != 1 || string(input.Parameters["key"]) != `"value"` {
		t.Fatal(input)
	}
	var own snapshotInput
	if err := json.Unmarshal([]byte(`{"transformers":[],"extractBodyCriteria":{},"repeatsAsScenarios":true}`), &own); err != nil {
		t.Fatal(err)
	}
	own.inheritSession(active)
	if len(own.Transformers) > 0 || own.Parameters != nil || own.Extract.Text != nil || !*own.Repeats {
		t.Fatal(own)
	}
}
