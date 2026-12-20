package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestMCPSettingsBoundaries(t *testing.T) {
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" || r.URL.RequestURI() != "/api/v1/projects/5/scenarios?view=settings" {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != `{"state":{"defaultContextExpression":"client"}}` {
			t.Error(string(data), err)
		}
		_, _ = w.Write(data)
	})
	query := map[string]any{"mockApiId": "5", "settingsType": "../users"}
	s.call("get_mock_api_settings", query, true)
	for _, settings := range []map[string]any{{"type": "../../users"}, {"type": "chaos", "enabled": false}, {"type": "rateLimits"}, {"type": "delayDistribution"}, {}} {
		s.call("update_mock_api_settings", map[string]any{"mockApiId": "5", "settings": settings}, true)
	}
	update := map[string]any{"mockApiId": "5", "settings": map[string]any{"type": "state", "state": map[string]any{"defaultContextExpression": "client"}}}
	if got := s.call("update_mock_api_settings", update, false); !strings.Contains(got, `"type":"state"`) {
		t.Fatal(got)
	}
}

func TestMCPContractSettingsGuard(t *testing.T) {
	const path = "/api/v1/projects/5/openapi-contract"
	const document = "openapi: 3.0.0\n# private-token\n"
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			t.Error(r.URL)
		}
		if r.Method == "GET" {
			if r.URL.RawQuery != "view=editor" {
				t.Error(r.URL)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"enabled": true, "document": document, "mode": "hard", "revision": "45", "validateResponses": true, "generateStubs": true})
			return
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || r.Method != "PUT" || r.Header.Get("Content-Type") != "application/yaml" || string(data) != document || r.URL.RawQuery != "generateDefaults=false&generateDocument=false&generateStubs=true&mode=soft&publicDocumentation=false&revision=45&scope=requests-and-responses" {
			t.Error(r.Method, r.URL, err)
		}
		w.WriteHeader(409)
		fmt.Fprint(w, "private-token")
	})
	query := map[string]any{"mockApiId": "5", "settingsType": "openapi"}
	if got := s.call("get_mock_api_settings", query, false); strings.Contains(got, `"document"`) || !strings.Contains(got, `"revision":"45"`) {
		t.Fatal(got)
	}
	for _, setting := range []map[string]any{{"revision": "44"}, {"mode": "soft"}, {"revision": "45", "enabled": false}, {"revision": "45", "document": "new"}, {"revision": "45", "generateStubs": "false"}, {"revision": "45", "mode": "fake"}} {
		setting["type"] = "openapi"
		s.call("update_mock_api_settings", map[string]any{"mockApiId": "5", "settings": setting}, true)
	}
	got := s.call("update_mock_api_settings", map[string]any{"mockApiId": "5", "settings": map[string]any{"type": "openapi", "revision": "45", "mode": "soft"}}, true)
	if !strings.Contains(got, "409") {
		t.Fatal(got)
	}
}

func TestMCPPortalSecurity(t *testing.T) {
	for _, security := range []string{"", "NONE", "OIDC"} {
		t.Run("server-"+security, func(t *testing.T) {
			var writes int
			s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					response := map[string]any{"enabled": true, "revision": "5", "document": "hidden document", "mode": "soft"}
					if security != "" {
						response["portalSecurity"] = security
					}
					_ = json.NewEncoder(w).Encode(response)
					return
				}
				writes++
				q := r.URL.Query()
				if r.Method != "PUT" || q.Get("portalSecurity") != "OIDC" || q.Get("publicDocumentation") != "true" || q.Get("revision") != "5" {
					t.Error(r.URL)
				}
				w.WriteHeader(204)
			})
			call := func(values map[string]any, fail bool) {
				values["type"] = "openapi"
				values["revision"] = "5"
				values["publicDocumentation"] = true
				got := s.call("update_mock_api_settings", map[string]any{"mockApiId": "5", "settings": values}, fail)
				if strings.Contains(got, "hidden document") {
					t.Fatal(got)
				}
			}
			call(map[string]any{"portalSecurity": "invalid"}, true)
			call(map[string]any{"portalSecurity": "OIDC"}, security == "")
			want := 0
			if security != "" {
				want++
			}
			if security == "OIDC" {
				call(map[string]any{}, false)
				want++
			}
			if writes != want {
				t.Fatalf("expected %d writes, got %d", want, writes)
			}
		})
	}
}
