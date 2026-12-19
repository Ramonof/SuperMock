package project

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type mockHostStore interface {
	utils.ProjectAuthorizer
	CreateMockAPI(context.Context, string, string, int) (models.MockAPI, error)
	MockAPI(context.Context, int) (models.MockAPI, error)
	MockProjectID(context.Context, string) (int, error)
}

type mockHosts struct {
	suffix string
	store  mockHostStore
	serve  http.HandlerFunc
}

// MockRouter keeps mock hosts outside the management router. Even a request
// for /api/v1/login or /projects/another-id on a reserved host is mock data.
func MockRouter(management, api *mux.Router, store mockHostStore, serve http.HandlerFunc, domain string) (*mux.Router, error) {
	if domain == "" {
		domain = "mock.localhost"
	}
	domain = strings.TrimSuffix(strings.ToLower(domain), ".")
	if len(domain) > 251 || net.ParseIP(domain) != nil {
		return nil, errors.New("invalid SUPERMOCK_MOCK_DOMAIN")
	}
	for _, label := range strings.Split(domain, ".") {
		if !models.ValidMockLabel(label) {
			return nil, errors.New("invalid SUPERMOCK_MOCK_DOMAIN")
		}
	}
	h := mockHosts{"." + domain, store, serve}
	api.HandleFunc("/mock-apis", h.create).Methods("POST", "OPTIONS")
	api.Handle("/mock-apis/{project_id}", utils.ProjectReadAccess(store, http.HandlerFunc(h.get))).Methods("GET")

	root := mux.NewRouter().SkipClean(true)
	root.MatcherFunc(func(r *http.Request, _ *mux.RouteMatch) bool {
		return strings.HasSuffix(mockHost(r.Host), h.suffix)
	}).HandlerFunc(h.route)
	root.NewRoute().Handler(management)
	return root, nil
}

func mockHost(authority string) string {
	// Only the HTTP authority selects a project. Forwarding headers are
	// request data and are never trusted for routing.
	host, _, _ := strings.Cut(authority, ":")
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

func (h mockHosts) route(w http.ResponseWriter, r *http.Request) {
	label := strings.TrimSuffix(mockHost(r.Host), h.suffix)
	if !models.ValidMockLabel(label) {
		http.NotFound(w, r)
		return
	}
	id, err := h.store.MockProjectID(r.Context(), label)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil || id < 1 {
		http.Error(w, "mock host lookup unavailable", http.StatusServiceUnavailable)
		return
	}
	// Enter the same authentication, matching, recording and journal pipeline
	// as /projects/{id}. Keep the original escaping, query and authority.
	req := r.Clone(r.Context())
	prefix := "/projects/" + strconv.Itoa(id)
	req.URL.Path = prefix + r.URL.Path
	if r.URL.RawPath != "" {
		req.URL.RawPath = prefix + r.URL.RawPath
	}
	h.serve(w, req)
	r.Body = req.Body
}

func (h mockHosts) create(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	actor, ok := utils.PrincipalFromContext(r.Context())
	if !ok || actor.UserID < 1 || actor.Role != "user" && actor.Role != "admin" {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	var input struct {
		API struct {
			Name     string `json:"name"`
			Hostname string `json:"hostname"`
		} `json:"mockApi"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		http.Error(w, "invalid mock API definition", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(input.API.Name)
	label := strings.ToLower(input.API.Hostname)
	if name == "" || strings.ContainsRune(name, 0) || label != "" && (!models.ValidMockLabel(label) || len(label)+len(h.suffix) > 253) {
		http.Error(w, "expected a name and an optional DNS label for hostname", http.StatusBadRequest)
		return
	}
	owner := 0
	if actor.Role == "user" {
		owner = actor.UserID
	}
	entry, err := h.store.CreateMockAPI(r.Context(), name, label, owner)
	if errors.Is(err, storage.ErrConflict) {
		http.Error(w, "mock API name or hostname already in use", http.StatusConflict)
		return
	}
	h.respond(w, entry, err, http.StatusCreated)
}

func (h mockHosts) get(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(mux.Vars(r)["project_id"], 10, 32)
	if err != nil || id < 1 {
		http.Error(w, "invalid mock API ID", http.StatusBadRequest)
		return
	}
	entry, err := h.store.MockAPI(r.Context(), int(id))
	h.respond(w, entry, err, http.StatusOK)
}

func (h mockHosts) respond(w http.ResponseWriter, entry models.MockAPI, err error, status int) {
	w.Header().Set("Cache-Control", "no-store")
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "mock API not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "mock API operation failed", http.StatusInternalServerError)
		return
	}
	if entry.Hostname != "" {
		entry.Host = entry.Hostname + h.suffix
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]models.MockAPI{"mockApi": entry})
}
