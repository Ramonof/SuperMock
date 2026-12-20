package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCLIWhoamiAndLogout(t *testing.T) {
	testConfig(t)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer private-session" {
			http.Error(w, "private-error", 401)
			return
		}
		switch r.URL.Path {
		case "/api/v1/validate-token":
			io.WriteString(w, `{"id":7,"user":"operator","role":"user","accessToken":"private-session"}`)
		case "/api/v1/users/7":
			io.WriteString(w, `{"id":7,"user":"operator","emailAddress":"user@example.test","passwordHash":"private-hash","marketingOptIn":true}`)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	cfg := cliConfig{Endpoint: s.URL}
	if err := cfg.setToken(s.URL, "private-session"); err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	if err := runCommand([]string{"whoami"}, &out, &diag); err != nil || !strings.Contains(out.String(), "operator") || !strings.Contains(out.String(), "user@example.test") || strings.Contains(out.String(), "private-") {
		t.Fatal(err, out.String())
	}
	out.Reset()
	t.Setenv("WMC_API_TOKEN", "private-session")
	if err := runCommand([]string{"whoami", "-o", "json"}, &out, &diag); err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if json.Unmarshal(out.Bytes(), &result) != nil || len(result) != 4 || result["id"] != float64(7) || result["emailAddress"] != "user@example.test" || !strings.Contains(diag.String(), "WMC_API_TOKEN") || strings.Contains(diag.String(), "private-") {
		t.Fatal(result, diag.String())
	}
	diag.Reset()
	if err := runCommand([]string{"logout"}, &out, &diag); err != nil || !strings.Contains(diag.String(), "still active") {
		t.Fatal(err, diag.String())
	}
	saved, err := readCLIConfig()
	if err != nil || saved != (cliConfig{Endpoint: s.URL}) {
		t.Fatal("logout did not remove just the credentials")
	}
	t.Setenv("WMC_API_TOKEN", "")
	if err := runCommand([]string{"whoami"}, io.Discard, io.Discard); err == nil {
		t.Fatal("accepted logged out session")
	}
}

func TestWhoamiRejectsUntrustedAPIResponses(t *testing.T) {
	testConfig(t)
	t.Setenv("SUPERMOCK_TOKEN", "private-token")
	for _, mode := range []string{"redirect", "missing", "unauthorized", "changed"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/validate-token" {
				if mode != "changed" || r.URL.Path != "/api/v1/users/2" {
					t.Error("followed unexpected redirect", r.URL)
				}
				io.WriteString(w, `{"id":3,"user":"different","emailAddress":"private-email"}`)
				return
			}
			switch mode {
			case "redirect":
				http.Redirect(w, r, "/elsewhere", 307)
			case "unauthorized":
				http.Error(w, "private-error", 401)
			case "missing":
				io.WriteString(w, `{"accessToken":"private-token"}`)
			case "changed":
				io.WriteString(w, `{"id":2,"user":"original"}`)
			}
		}))
		var out bytes.Buffer
		err := whoamiCommand(context.Background(), []string{"--api", s.URL}, &out, &out)
		s.Close()
		if err == nil || strings.Contains(err.Error()+out.String(), "private-") {
			t.Fatal(mode, err, out.String())
		}
	}
}
