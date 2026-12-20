package rest

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"github.com/gorilla/mux"
	"html/template"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const sandboxHeader = "X-SuperMock-Sandbox"

type sandboxExample struct {
	Slug string `json:"slug"`
	Path string `json:"path"`
	Body string `json:"body,omitempty"`
}

func (e sandboxExample) Method() string {
	if e.Body != "" {
		return "POST"
	}
	return "GET"
}

// Explicit allowlist, never consult workspace templates or user projects.
// Identity providers are intentionally excluded from this unauthenticated surface.
var sandboxExamples = []sandboxExample{
	{"openai", "/v1/models", ""},
	{"anthropic", "/v1/messages", `{"model":"local-claude","messages":[{"role":"user","content":"hi"}],"max_tokens":128}`},
	{"gemini", "/v1beta/models", ""},
	{"github", "/user", ""},
	{"okta", "/api/v1/users", ""},
	{"stripe", "/v1/customers", ""},
	{"discord", "/api/v10/users/@me", ""},
	{"elevenlabs", "/v1/models", ""},
	{"hugging-face", "/api/models?search=ticket", ""},
	{"jira-cloud", "/rest/api/3/myself", ""},
	{"perplexity", "/search", `{"query":"offline"}`},
	{"resend", "/emails?limit=10", ""},
	{"snowflake", "/api/v2/statements", `{"statement":"SELECT 1"}`},
	{"tavily", "/search", `{"query":"offline"}`},
	{"whatsapp-business", "/v23.0/111222333/phone_numbers", ""},
}

//go:embed sandboxes.html
var sandboxHTML string
var sandboxPage = template.Must(template.New("sandbox").Parse(sandboxHTML))

type sandboxSession struct {
	slug      string
	handler   http.Handler
	remaining int
	expiry    time.Time
}
type publicSandboxes struct {
	mu       sync.Mutex
	sessions map[string]*sandboxSession
	active   chan struct{}
}

func RegisterSandboxes(router *mux.Router) {
	s := &publicSandboxes{sessions: map[string]*sandboxSession{}, active: make(chan struct{}, 16)}
	router.HandleFunc("/sandboxes", s.index).Methods("GET", "HEAD")
	router.HandleFunc("/sandboxes/", s.index).Methods("GET", "HEAD")
	router.HandleFunc("/sandboxes/catalog.json", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, sandboxExamples) }).Methods("GET")
	router.PathPrefix("/sandboxes/{provider}/").Handler(s)
}
func (s *publicSandboxes) index(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	nonce := rand.Text()
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'nonce-"+nonce+"'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")
	_ = sandboxPage.Execute(w, map[string]any{"Examples": sandboxExamples, "Nonce": nonce})
}
func sandboxEnabled(slug string) bool {
	for _, example := range sandboxExamples {
		if slug == example.Slug {
			return true
		}
	}
	return false
}
func (s *publicSandboxes) session(slug, key string, create bool) (http.Handler, string, int) {
	if key != "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		existing := s.sessions[key]
		if existing == nil || existing.slug != slug || existing.remaining <= 0 || !time.Now().Before(existing.expiry) {
			return nil, "", 410
		}
		existing.remaining--
		return existing.handler, key, 200
	}
	lib, err := builtinTemplates()
	if err != nil {
		return nil, "", 503
	}
	raw, err := json.Marshal(map[string]any{"mappings": lib.items["builtin."+slug].Mappings})
	if err != nil {
		return nil, "", 503
	}
	handler, err := NewPlayback(raw)
	if err != nil {
		return nil, "", 503
	}
	if !create {
		return handler, "", 200
	}
	switch slug {
	case "github", "okta", "stripe":
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(s.sessions) >= 128 {
			return nil, "", 429
		}
		key = rand.Text()
		const ttl = 5 * time.Minute
		s.sessions[key] = &sandboxSession{slug, handler, 31, time.Now().Add(ttl)}
		time.AfterFunc(ttl, func() { s.mu.Lock(); delete(s.sessions, key); s.mu.Unlock() })
	}
	return handler, key, 200
}
func (s *publicSandboxes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	slug := mux.Vars(r)["provider"]
	if !sandboxEnabled(slug) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Access-Control-Expose-Headers", sandboxHeader)
	select {
	case s.active <- struct{}{}:
		defer func() { <-s.active }()
	default:
		http.Error(w, "sandbox busy", 429)
		return
	}
	if len(r.Header.Values(sandboxHeader)) > 1 || len(r.URL.RequestURI()) > 4096 {
		http.Error(w, "invalid sandbox request", 400)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		http.Error(w, "request exceeds 16 KiB", 413)
		return
	}
	handler, key, status := s.session(slug, r.Header.Get(sandboxHeader), r.Method == "POST")
	if status != 200 {
		http.Error(w, http.StatusText(status), status)
		return
	}
	if key != "" {
		w.Header().Set(sandboxHeader, key)
	}
	// Only pass content negotiation to the in-memory fixture. No cookies,
	// API keys, forwarded addresses, or management sessions reach playback.
	req := r.Clone(r.Context())
	req.Body = io.NopCloser(bytes.NewReader(data))
	req.Header = make(http.Header)
	for _, name := range []string{"Content-Type", "Accept", "Last-Event-ID"} {
		if value := r.Header.Get(name); value != "" {
			req.Header.Set(name, value)
		}
	}
	req.RequestURI = strings.TrimPrefix(req.URL.RequestURI(), "/sandboxes/"+slug)
	http.StripPrefix("/sandboxes/"+slug, handler).ServeHTTP(w, req)
}
