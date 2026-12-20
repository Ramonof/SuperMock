package rest

import (
	"net/http/httptest"
	"testing"
	"time"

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

func TestJournalClientIPCapture(t *testing.T) {
	field, err := csvReference("request.clientIp")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		settings   models.JournalSettings
		addr, want string
	}{
		{models.JournalSettings{}, "192.0.2.12:80", ""},
		{models.JournalSettings{RecordOrigin: true}, "192.0.2.12:80", ""},
		{models.JournalSettings{RecordClientIP: true}, "invalid", ""},
		{models.JournalSettings{RecordClientIP: true}, "[2001:db8::1]:4912", "2001:db8::1"},
		{models.JournalSettings{RecordClientIP: true, RecordOrigin: true}, "192.0.2.12:80", "192.0.2.12"},
	} {
		store := &recordingJournalStore{testStore: &testStore{}, settings: tc.settings}
		req := httptest.NewRequest("GET", "/projects/1/ip", nil)
		req.RemoteAddr = tc.addr
		req.Header.Set("X-Forwarded-For", "203.0.113.55")
		New(nil, store, store, store, store).ServeStub(httptest.NewRecorder(), req)
		if len(store.logs) != 1 {
			t.Fatal(store.logs)
		}
		entry := store.logs[0]
		if !tc.settings.RecordOrigin && tc.want == "" && entry.RequestFields != nil {
			t.Fatal(entry.RequestFields)
		}
		got, exists := loggedRequest(entry, time.Time{})["clientIp"]
		if exists != (tc.want != "") || exists && got != tc.want {
			t.Errorf("%q: got %v, present=%v", tc.addr, got, exists)
		}
		meta := journalMetadata(entry, nil)
		var missing bool
		meta.missingCapture = &missing
		if value, ok := meta.lookup(*field); value != tc.want || ok != (tc.want != "") || missing == ok {
			t.Fatal(value, ok, missing)
		}
	}
}
