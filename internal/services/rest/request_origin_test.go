package rest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestRequestOriginTemplates(t *testing.T) {
	stub := models.RestStub{Name: "origin", Path: "/origin", Method: "GET", Type: "template",
		ResponseBody:    "{{request.scheme}} {{request.host}} {{request.port}}",
		ResponseHeaders: `{"X-Origin":"{{request.baseUrl}}"}`}
	if err := validateRestStub(stub); err != nil {
		t.Fatal(err)
	}
	handler := http.HandlerFunc(newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub)
	plain, encrypted := httptest.NewServer(handler), httptest.NewTLSServer(handler)
	defer plain.Close()
	defer encrypted.Close()
	for _, tc := range []struct {
		server             *httptest.Server
		host, body, origin string
	}{
		{plain, "mock.example", "http mock.example 80", "http://mock.example"},
		{plain, "mock.example:80", "http mock.example 80", "http://mock.example"},
		{plain, "mock.example:443", "http mock.example 443", "http://mock.example:443"},
		{encrypted, "mock.example", "https mock.example 443", "https://mock.example"},
		{encrypted, "[::1]:443", "https ::1 443", "https://[::1]"},
		{encrypted, "[2001:db8::1]:8443", "https 2001:db8::1 8443", "https://[2001:db8::1]:8443"},
	} {
		t.Run(tc.origin, func(t *testing.T) {
			req, err := http.NewRequest("GET", tc.server.URL+"/projects/7/origin?x=1", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Host = tc.host
			req.Header.Set("X-Forwarded-Host", "different.example")
			req.Header.Set("X-Forwarded-Proto", "https")
			res, err := tc.server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			data, err := io.ReadAll(res.Body)
			if err != nil || res.StatusCode != 200 || string(data) != tc.body || res.Header.Get("X-Origin") != tc.origin {
				t.Fatalf("status %d, origin %q, body %q, error %v", res.StatusCode, res.Header.Get("X-Origin"), data, err)
			}
		})
	}
}
