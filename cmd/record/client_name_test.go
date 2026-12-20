package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCLIManagementUserAgent(t *testing.T) {
	prefix := "SuperMockCLI/" + cliVersion
	for _, tc := range []struct{ input, suffix string }{
		{"", ""}, {"   ", ""}, {"  CI build  ", " CI build"}, {"CI\r\nX-Injected: yes", ""},
		{strings.Repeat("Я", 199) + "🌱z", " " + strings.Repeat("Я", 199) + "🌱"},
	} {
		t.Setenv("WMC_CLIENT", tc.input)
		t.Setenv("WMC_API_TOKEN", "private-value")
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.UserAgent() != prefix+tc.suffix || r.Header.Get("X-Injected") != "" || r.Header.Get("Authorization") != "Bearer private-value" {
				t.Error("unexpected integration or authorization header")
			}
			if r.URL.Path != "/api/v1/check" {
				t.Error("followed redirect")
			}
			http.Redirect(w, r, "/other", http.StatusFound)
		}))
		client, err := newAdminClient(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.post(context.Background(), "/check", nil)
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 302 {
			t.Fatal(resp.StatusCode)
		}
	}
}

func TestCLIManagementTransportIsolation(t *testing.T) {
	t.Setenv("WMC_CLIENT", "private-pipeline")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.UserAgent(), "private-pipeline") != (r.URL.Path == "/managed") {
			t.Error("client name escaped management transport")
		}
	}))
	defer srv.Close()
	req, err := http.NewRequest("GET", srv.URL+"/managed", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := managementHTTPClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if req.UserAgent() != "" {
		t.Fatal("transport modified caller's headers")
	}
	req.URL.Path = "/unmanaged"
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}
