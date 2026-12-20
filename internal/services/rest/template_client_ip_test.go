package rest

import (
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestTemplateClientIP(t *testing.T) {
	for _, tc := range []struct{ addr, ip string }{
		{"192.0.2.7:2345", "192.0.2.7"}, {"[2001:db8::1]:8080", "2001:db8::1"},
		{"192.0.2.13", "192.0.2.13"}, {"::1", "::1"}, {"[fe80::1%eth0]:80", "fe80::1"},
		{"[::ffff:192.0.2.8]:9200", "192.0.2.8"}, {"", ""}, {"untrusted:8080", ""},
	} {
		req := httptest.NewRequest("GET", "/projects/1/ip", nil)
		req.RemoteAddr = tc.addr
		req.Header.Set("X-Forwarded-For", "203.0.113.8")
		req.Header.Set("Forwarded", "for=203.0.113.9")
		r := templateRenderer{request: newRequestMetadata(req, "/ip")}
		got, err := r.render(`{{request.clientIp}}|{{originalRequest.clientIp}}|{{val request.clientIp or='none'}}`, 256)
		value := tc.ip
		if value == "" {
			value = "none"
		}
		if err != nil || got != tc.ip+"|"+tc.ip+"|"+value {
			t.Errorf("%s=%s, %v", tc.addr, got, err)
		}
	}
}

func TestClientIPTemplateFromMappingAndJournal(t *testing.T) {
	stub := models.RestStub{Method: "GET", Path: "/ip", Name: "peer", Type: "template", ResponseBody: `{{request.clientIp}}`, ResponseHeaders: `{"X-Peer":"{{request.clientIp}}"}`}
	mapping, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/projects/1/ip", nil)
	req.RemoteAddr = "[2001:db8::1]:3456"
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "2001:db8::1" || w.Header().Get("X-Peer") != "2001:db8::1" {
		t.Fatal(w.Code, w.Body, w.Header())
	}
	meta := journalMetadata(models.RestRequestLog{Path: "/ip"}, nil)
	var missing bool
	meta.missingCapture = &missing
	field, err := csvReference("request.clientIp")
	if err != nil {
		t.Fatal(err)
	}
	if value, ok := meta.lookup(*field); ok || value != "" || !missing {
		t.Fatal(value, ok, missing)
	}
}
