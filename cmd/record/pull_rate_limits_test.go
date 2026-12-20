package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const pulledLimit = `{"rateLimits":{"slow":{"rate":1,"unit":"days"}},"default":"slow"}`
const pulledRoutes = `{"mappings":[{"request":{"urlPath":"/limited"},"response":{"body":"limited","transformers":["rate-limit"],"transformerParameters":{"rateLimitName":"slow"}}},{"request":{"urlPath":"/normal"},"response":{"body":"normal"}}]}`

func TestPullRateLimitsAndRun(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "local-test")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer local-test" {
			t.Error(r.Method, r.URL)
		}
		switch r.URL.Path {
		case "/api/v1/mock-apis/9":
			fmt.Fprint(w, `{"mockApi":{"id":"9","name":"Orders"}}`)
		case "/api/v1/projects/9/wiremock":
			fmt.Fprint(w, pulledRoutes)
		case "/api/v1/projects/9/rate-limits":
			fmt.Fprint(w, pulledLimit)
		case "/api/v1/projects/9/grpc/stub":
			fmt.Fprint(w, "[]")
		case "/api/v1/projects/9/grpc/descriptor-set", "/api/v1/projects/9/openapi-contract", "/api/v1/projects/9/graphql-schema":
			w.WriteHeader(204)
		default:
			t.Error(r.URL)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	dir := filepath.Join(t.TempDir(), ".wiremock")
	args := []string{"mock-apis", "pull", "9", "--api", server.URL, "--wiremock-dir", dir, "--include-rate-limits"}
	if err := runCommand(args, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "api-9", "rate-limits.yaml")); err != nil || string(data) != pulledLimit {
		t.Fatal(string(data), err)
	}
	routes := startPlayback(t, 1, "--wiremock-dir", dir)
	playbackRequest(t, "GET", routes["Orders"]+"/limited", "", 200)
	playbackRequest(t, "GET", routes["Orders"]+"/normal", "", 429)
}

func TestPullRateLimitsPreflight(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "local-test")
	for _, bad := range []string{"unavailable", `{"rateLimits":{}}`, `{"rateLimits":{"slow":{"rate":1,"unit":"days","unknown":true}}}`, `{"rateLimits":{"slow":{"rate":0,"unit":"days"}}}`, "not json"} {
		t.Run(bad, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/projects/1/wiremock", "/api/v1/projects/2/wiremock":
					fmt.Fprint(w, pulledRoutes)
				case "/api/v1/projects/1/rate-limits":
					fmt.Fprint(w, pulledLimit)
				case "/api/v1/projects/2/rate-limits":
					if bad == "unavailable" {
						http.Error(w, "local-test", 403)
					} else {
						fmt.Fprint(w, bad)
					}
				default:
					t.Error(r.URL)
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			cfg := writeManifest(t, "api: "+server.URL+"\nservices:\n  a: {project: 1, type: unstructured}\n  b: {project: 2, type: unstructured}\n")
			root := filepath.Dir(cfg)
			writePlayback(t, root, "a/rate-limits.yaml", "keep")
			err := runCommand([]string{"mock-apis", "pull", "--all", "--include-rate-limits", "--overwrite", "--config", cfg}, io.Discard, io.Discard)
			if err == nil || strings.Contains(err.Error(), "local-test") || !strings.Contains(err.Error(), `service "b"`) {
				t.Fatal(err)
			}
			if data, _ := os.ReadFile(filepath.Join(root, "a/rate-limits.yaml")); string(data) != "keep" {
				t.Fatal(string(data))
			}
			if _, err := os.Stat(filepath.Join(root, "a", "stub-mappings.yaml")); !os.IsNotExist(err) {
				t.Fatal("partial pull", err)
			}
		})
	}
}
