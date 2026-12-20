package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestWireMockClientIPDispatchAndRoundTrip(t *testing.T) {
	const input = `{"request":{"method":"GET","urlPath":"/ip","clientIp":{"or":[{"equalTo":"127.0.0.1"},{"matches":"2001:db8:.*"}]}},"response":{"status":201,"body":"matched"}}`
	var m wireMapping
	dec := json.NewDecoder(strings.NewReader(input))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(stub.RequestConditions)
	if err != nil {
		t.Fatal(err)
	}
	var restored models.RequestConditions
	if err := json.Unmarshal(data, &restored); err != nil || restored.Count() != 1 {
		t.Fatal(string(data), err)
	}
	stub.RequestConditions = &restored
	out, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out.Request)
	if err != nil || !strings.Contains(string(raw), `"clientIp":{"or":[{"equalTo":"127.0.0.1"},{"matches":"2001:db8:.*"}]}`) {
		t.Fatal(string(raw), err)
	}
	svc := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for _, tc := range []struct {
		addr   string
		status int
	}{{"127.0.0.1:123", 201}, {"[2001:db8::7]:4512", 201}, {"192.0.2.3:999", 404}, {"", 404}} {
		r := httptest.NewRequest("GET", "/projects/1/ip", nil)
		r.RemoteAddr = tc.addr
		r.Header.Set("X-Forwarded-For", "127.0.0.1")
		w := httptest.NewRecorder()
		svc.ServeStub(w, r)
		if w.Code != tc.status {
			t.Errorf("%q matched %d, want %d", tc.addr, w.Code, tc.status)
		}
		if diff := restored.MismatchedRequestFields(r); tc.status == 404 && (len(diff) != 1 || diff[0] != "clientIp") || tc.status == 201 && len(diff) > 0 {
			t.Errorf("%q diff %v", tc.addr, diff)
		}
	}
}

func TestClientIPMatcherValidation(t *testing.T) {
	for _, bad := range []string{`null`, `{}`, `"127.0.0.1"`, `{"matches":"["}`, `{"equalTo":"a","matches":"b"}`, `{"bogus":"b"}`} {
		doc := `{"clientIp":` + bad + `}`
		var c models.RequestConditions
		if err := json.Unmarshal([]byte(doc), &c); err == nil {
			t.Errorf("accepted native %s", doc)
		}
		if _, err := CompileRecordingRules([]byte(`[{"template":{"request":` + doc + `}}]`)); err == nil {
			t.Errorf("accepted filter %s", doc)
		}
	}
}

func TestRecordingClientIPFilterAndPatch(t *testing.T) {
	rules, err := CompileRecordingRules([]byte(`[{"filter":{"request":{"clientIp":{"equalTo":"192.0.2.15"}}},"template":{"request":{"clientIp":{"matches":"192[.]0[.]2[.][0-9]+"}}}}]`))
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{"192.0.2.15:88", "192.0.2.11:77"} {
		m := wireMapping{Request: &wireRequest{Method: "GET", Path: "/x"}, Response: &wireResponse{Status: 200}}
		r := httptest.NewRequest("GET", "/x", nil)
		r.RemoteAddr = addr
		ok, err := rules.transform(&m, r, requestTarget{path: "/x", full: "/x"}, nil)
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		doc, _ := json.Marshal(m.Request)
		if strings.Contains(string(doc), "clientIp") != (addr == "192.0.2.15:88") {
			t.Fatal(addr, string(doc))
		}
	}
}
