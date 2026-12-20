package rest

import (
	"encoding/json"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/responsefile"
)

func TestWireRecordingThreshold(t *testing.T) {
	for raw, want := range map[string]int64{`"1 kb"`: 1024, `"1.5 MB"`: 1572864, `"18.2 GB"`: 19542101196, `"255"`: 255, `0`: 0, `3`: 3, `"1.0 KB"`: 1024, `"1 b"`: 1} {
		var n bodyThreshold
		if err := json.Unmarshal([]byte(raw), &n); err != nil || int64(n) != want {
			t.Errorf("%s: %d %v", raw, n, err)
		}
	}
	for _, raw := range []string{`"-1"`, `"1k"`, `""`, `"9223372036854775808"`, `"100000000000000 GB"`, `true`, `"1.2.3 MB"`, `"1e9"`, `"1/2"`} {
		var n bodyThreshold
		if json.Unmarshal([]byte(raw), &n) == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestWireRecordingExtractBody(t *testing.T) {
	const key = "bcf69e24-2d62-4c47-a432-5ab5addd0ca2"
	n := bodyThreshold(4)
	for _, tc := range []struct {
		kind, media, body string
		binary, extract   bool
	}{
		{"text", "text/plain", "abcd", false, false},
		{"text", "application/json", "абв", false, false},
		{"text", "text/plain", "абвгд", false, true},
		{"text", "text/plain", "😀😀", false, false},
		{"text", "text/plain", "😀😀!", false, true},
		{"text", "application/octet-stream", "abcde", true, true},
		{"text", "image/png", "abcde", false, false},
		{"base64", "image/png", "AAECAw==", true, false},
		{"base64", "image/png", "AAECAwQ=", true, true},
		{"text", "text/plain", "{{request.method}}", false, true},
	} {
		s := models.RestStub{Type: tc.kind, ResponseBody: tc.body, ResponseHeaders: `{"Content-Type":"` + tc.media + `"}`, MappingUUID: key, MappingTemporary: true}
		c := extractBodyCriteria{Text: &n}
		if tc.binary {
			c = extractBodyCriteria{Binary: &n}
		}
		before := importRouteKey(s)
		if err := c.apply(&s); err != nil || (recordedFileName(s) != "") != tc.extract || importRouteKey(s) != before {
			t.Errorf("%+v: %v", tc, err)
			continue
		}
		if !tc.extract {
			continue
		}
		r := &wireResponse{Status: 200}
		if err := referenceRecordedFile(s, r); err != nil || r.FileName == nil {
			t.Fatal(r, err)
		}
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		var m wireMapping
		if err = json.Unmarshal([]byte(`{"request":{"method":"GET","url":"/asset"},"response":`+string(raw)+`}`), &m); err != nil {
			t.Fatal(err)
		}
		stub, err := m.stub(1)
		if err != nil || stub.ResponseBody != tc.body || stub.Type != tc.kind || stub.RequestConditions == nil || !stub.RequestConditions.RecordedBodyFile {
			t.Fatal(tc, stub, err)
		}
		m.Response.Body = &tc.body
		if _, err := m.stub(1); err == nil {
			t.Error("accepted multiple bodies")
		}
	}
	for _, name := range []string{"../recorded-" + key + ".txt", "recorded-" + key + ".txt/../", "recorded-" + key + ".exe", "recorded-" + strings.ToUpper(key) + ".txt", "recorded-42.bin"} {
		if responsefile.RecordingKey(name) != "" {
			t.Error(name)
		}
	}
}
