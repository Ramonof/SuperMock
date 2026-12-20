package rest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWireRecordingFiltersAndHeaders(t *testing.T) {
	var opts wireRecordingOptions
	err := json.Unmarshal([]byte(`{"filters":{"method":"POST","urlPathPattern":"/pay/.*","queryParameters":{"a":{"equalTo":"1"}},"bodyPatterns":[{"contains":"yes"}]},"captureHeaders":{"x-plan":{"caseInsensitive":true},"X-Multi":{},"X-Optional":{}}}`), &opts)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := opts.compile()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/pay/5?a=1", nil)
	req.Header = http.Header{"X-Plan": {"Live"}, "X-Multi": {"A", "B"}, "X-Private": {"secret"}}
	target := requestTarget{path: "/pay/5", full: "/pay/5?a=1"}
	if !spec.matches(req, target, []byte("yes")) || spec.matches(req, target, []byte("no")) {
		t.Fatal("filter failed")
	}
	req.Method = "GET"
	if spec.matches(req, target, []byte("yes")) {
		t.Fatal("accepted GET")
	}
	req.Method = "POST"
	stub, err := proxyRecordedStub(1, target.full, req.Method, nil, 200, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	mapping, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	if err = spec.capture(&mapping, req, target, nil); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(mapping)
	if len(mapping.Request.Headers) != 2 || strings.Contains(string(raw), "secret") || !strings.Contains(string(raw), "hasExactly") {
		t.Fatal(string(raw))
	}
	replay, err := mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Plan", "LIVE")
	if !replay.RequestConditions.MatchesRequestFields(req) {
		t.Fatal(string(raw))
	}
	req.Header.Add("X-Multi", "C")
	if replay.RequestConditions.MatchesRequestFields(req) {
		t.Fatal("extra value matched")
	}
}

func TestWireRecordingRejectsPrivateHeaders(t *testing.T) {
	for _, name := range []string{"authorization", "COOKIE", "Forwarded", "X-Forwarded-For", "X-Api-Key", "X-Real-Ip", "Connection", "Transfer-Encoding", "Host", "Proxy-Authorization", "bad name", recorderHop} {
		opts := wireRecordingOptions{Headers: map[string]captureHeaderOptions{name: {}}}
		if _, err := opts.compile(); err == nil {
			t.Error(name)
		}
	}
}
