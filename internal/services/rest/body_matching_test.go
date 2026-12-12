package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

type unreadableBody struct{}

func (unreadableBody) Read([]byte) (int, error) { return 0, errors.New("body read failed") }
func (unreadableBody) Close() error             { return nil }

func TestBodySelectionPreservesInputForTheResponse(t *testing.T) {
	fallback := models.RestStub{ID: 1, Name: "fallback", Method: "POST", Path: "/echo", Type: "text", ResponseBody: "default"}
	selected := fallback
	selected.ID, selected.Name, selected.Type, selected.ResponseBody = 2, "echo", "template", "{{{request.body}}}"
	if err := json.Unmarshal([]byte(`{"bodyPatterns":[{"contains":"marker"},{"matches":"start.*end"}]}`), &selected.RequestConditions); err != nil {
		t.Fatal(err)
	}
	first := selected
	first.RequestConditions = nil
	first.ID, first.Name = 3, "other"
	if err := json.Unmarshal([]byte(`{"bodyPatterns":[{"contains":"bad"},{"contains":"first"},{"contains":"choice"}]}`), &first.RequestConditions); err != nil {
		t.Fatal(err)
	}
	service := newTestService(&testStore{stubs: []models.RestStub{fallback, first, selected}})
	for _, tc := range []struct{ body, want string }{{"start\nmarker\nend", "start\nmarker\nend"}, {"contains marker", "default"}, {"", "default"}} {
		out := httptest.NewRecorder()
		service.ServeStub(out, httptest.NewRequest("POST", "/projects/1/echo", strings.NewReader(tc.body)))
		if out.Code != 200 || out.Body.String() != tc.want {
			t.Fatalf("input %q: %d %q", tc.body, out.Code, out.Body)
		}
	}
	out := httptest.NewRecorder()
	service.ServeStub(out, httptest.NewRequest("POST", "/projects/1/echo", bytes.NewReader(make([]byte, 1<<20+1))))
	if out.Code != 413 {
		t.Fatalf("oversized input: %d", out.Code)
	}
	request := httptest.NewRequest("POST", "/projects/1/echo", nil)
	request.Body = unreadableBody{}
	out = httptest.NewRecorder()
	service.ServeStub(out, request)
	if out.Code != 400 {
		t.Fatalf("unreadable input: %d", out.Code)
	}
	priority := int32(1)
	fallback.Priority = &priority
	out = httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{selected, fallback}}).ServeStub(out, request)
	if out.Code != 200 || out.Body.String() != "default" {
		t.Fatalf("higher priority route read body: %d %q", out.Code, out.Body)
	}
}

func TestBodyPatternsSurviveMappingAndVariantRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		pattern string
		input   []byte
		match   bool
	}{
		{`{"binaryEqualTo":"AP8="}`, []byte{0, 255}, true},
		{`{"binaryEqualTo":"AP8="}`, []byte{0, 254}, false},
		{`{"binaryEqualTo":""}`, nil, true},
		{`{"absent":true}`, nil, true},
		{`{"absent":true}`, []byte(" "), false},
		{`{"equalTo":"data","caseInsensitive":true}`, []byte("DATA"), true},
	} {
		var m wireMapping
		if err := json.Unmarshal([]byte(`{"request":{"urlPath":"/x","bodyPatterns":[`+tc.pattern+`]},"response":{"body":"ok"}}`), &m); err != nil {
			t.Fatal(err)
		}
		s, err := m.stub(1)
		if err != nil {
			t.Fatal(err)
		}
		variant, err := json.Marshal(variantFromStub(s))
		if err != nil {
			t.Fatal(err)
		}
		var restored openAPIVariant
		if err := json.Unmarshal(variant, &restored); err != nil {
			t.Fatal(err)
		}
		exported, err := mappingFromStub(restored.stub(1, "/x", "ANY"))
		if err != nil {
			t.Fatal(err)
		}
		wire, err := json.Marshal(exported)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(wire, &m); err != nil {
			t.Fatal(err)
		}
		result, err := m.stub(2)
		if err != nil || result.RequestConditions.Count() != 1 || result.RequestConditions.MatchesBody(tc.input) != tc.match {
			t.Fatalf("pattern %s: %s, %v", tc.pattern, wire, err)
		}
	}
	for _, pattern := range []string{`{"binaryEqualTo":null}`, `{"binaryEqualTo":"??"}`, `{"binaryEqualTo":"AA==","matches":".*"}`, `{"unknown":true}`} {
		var m models.BodyMatcher
		if err := json.Unmarshal([]byte(pattern), &m); err == nil {
			t.Errorf("accepted %s", pattern)
		}
	}
}
