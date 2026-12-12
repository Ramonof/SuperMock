package models

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/textproto"
	"strings"
	"testing"
)

func TestMultipartPartSelection(t *testing.T) {
	var payload bytes.Buffer
	writer := multipart.NewWriter(&payload)
	for _, part := range []struct{ name, kind, data string }{
		{"metadata", "application/json", `{"sku":"A"}`}, {"file", "application/octet-stream", "\x00\xff"},
	} {
		header := textproto.MIMEHeader{}
		header.Set("Content-Disposition", `form-data; name="`+part.name+`"`)
		header.Set("Content-Type", part.kind)
		w, err := writer.CreatePart(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(part.data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	body := NewRequestBody(payload.Bytes(), writer.FormDataContentType())
	for _, tc := range []struct {
		rules string
		want  bool
	}{
		{`[{"headers":{"content-type":{"contains":"json"}},"bodyPatterns":[{"equalToJson":{"sku":"A"}}]}]`, true},
		{`[{"name":"metadata","bodyPatterns":[{"binaryEqualTo":"AP8="}]}]`, false},
		{`[{"matchingType":"ANY","name":"metadata"},{"name":"file","bodyPatterns":[{"binaryEqualTo":"AP8="}]}]`, true},
		{`[{"matchingType":"ALL","headers":{"Content-Disposition":{"contains":"form-data"}}}]`, true},
		{`[{"matchingType":"ALL","headers":{"Content-Type":{"contains":"json"}}}]`, false},
		{`[{"name":"missing"}]`, false}, {`[{}]`, true},
	} {
		var c RequestConditions
		if err := json.Unmarshal([]byte(`{"multipartPatterns":`+tc.rules+`}`), &c); err != nil {
			t.Fatal(err)
		}
		stored, err := c.Value()
		var reloaded RequestConditions
		if err != nil || reloaded.Scan(stored) != nil || body.Matches(&reloaded) != tc.want {
			t.Fatal(tc, stored)
		}
	}
	var anyPart RequestConditions
	if err := json.Unmarshal([]byte(`{"multipartPatterns":[{}]}`), &anyPart); err != nil {
		t.Fatal(err)
	}
	for _, input := range []*RequestBody{
		NewRequestBody(payload.Bytes(), "multipart/form-data"),
		NewRequestBody(payload.Bytes(), "application/json; boundary="+writer.Boundary()),
		NewRequestBody(bytes.TrimSuffix(payload.Bytes(), []byte("--"+writer.Boundary()+"--\r\n")), writer.FormDataContentType()),
		NewRequestBody([]byte("--x--\r\n"), "multipart/form-data; boundary=x"),
		NewRequestBody([]byte(strings.Repeat("--x\r\n\r\na\r\n", 1001)+"--x--\r\n"), "multipart/form-data; boundary=x"),
	} {
		if input.Matches(&anyPart) {
			t.Fatal("accepted invalid, empty or oversized multipart")
		}
	}
}

func TestInvalidMultipartPattern(t *testing.T) {
	for _, bad := range []string{`null`, `{"matchingType":"SOME"}`, `{"headers":{"Bad:Field":{"equalTo":"x"}}}`, `{"headers":{"X":{"equalTo":"a"},"x":{"equalTo":"b"}}}`, `{"bodyPatterns":[{"unknown":true}]}`, `{"unexpected":true}`} {
		var m MultipartPattern
		if err := json.Unmarshal([]byte(bad), &m); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
