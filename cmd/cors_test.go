package app

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCORSMiddlewareAllowsOnlyConfiguredOrigins(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := CORSMiddleware(logger, []string{"https://ui.example"})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, tc := range []struct{ origin, want string }{
		{"https://ui.example", "https://ui.example"},
		{"https://attacker.example", ""},
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Origin", tc.origin)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if got := res.Header().Get("Access-Control-Allow-Origin"); got != tc.want {
			t.Errorf("origin %q: allow-origin=%q, want %q", tc.origin, got, tc.want)
		}
		if got := res.Header().Get("Access-Control-Allow-Credentials"); got != "" && tc.want == "" {
			t.Errorf("untrusted origin received credential permission %q", got)
		}
	}
}

func TestCORSPreflight(t *testing.T) {
	handler := CORSMiddleware(slog.Default(), []string{" https://ui.example "})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("preflight reached application") }))
	for _, origin := range []string{"https://ui.example", "https://ui.example.invalid"} {
		req := httptest.NewRequest(http.MethodOptions, "/api/v1/projects", nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", "POST")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		h := res.Header()
		if res.Code/100 != 2 || h.Get("Vary") != "Origin" {
			t.Fatalf("preflight status %d headers %v", res.Code, h)
		}
		if origin == "https://ui.example" {
			if h.Get("Access-Control-Allow-Origin") != origin || h.Get("Access-Control-Allow-Credentials") != "true" || h.Get("Access-Control-Allow-Methods") == "" {
				t.Fatal(h)
			}
		} else if h.Get("Access-Control-Allow-Origin") != "" || h.Get("Access-Control-Allow-Credentials") != "" {
			t.Fatal(h)
		}
	}
}

func TestWireMockVersionHeaderAccess(t *testing.T) {
	handler := CORSMiddleware(slog.Default(), []string{"https://ui.example"})(http.NotFoundHandler())
	for _, origin := range []string{"https://ui.example", "https://other.example"} {
		for _, method := range []string{"OPTIONS", "GET"} {
			req := httptest.NewRequest(method, "/api/v1/projects/4/wiremock", nil)
			req.Header.Set("Origin", origin)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			allowed := origin == "https://ui.example"
			if strings.Contains(rec.Header().Get("Access-Control-Allow-Headers"), "If-Match") != allowed || (rec.Header().Get("Access-Control-Expose-Headers") == "ETag") != allowed {
				t.Fatal(origin, method, rec.Header())
			}
		}
	}
}
