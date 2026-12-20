package project

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type mockHostStore interface {
	utils.ProjectAuthorizer
	CreateMockAPI(context.Context, models.MockAPI, int) (models.MockAPI, error)
	UpdateMockAPI(context.Context, int, int, models.MockAPIUpdate) (models.MockAPI, error)
	MockAPI(context.Context, int) (models.MockAPI, error)
	MockProjectID(context.Context, string) (int, error)
}

type mockHosts struct {
	suffix string
	origin *url.URL
	store  mockHostStore
	serve  http.HandlerFunc
	hosts  []servingHost
}

// MockRouter keeps mock hosts outside the management router. Even a request
// for /api/v1/login or /projects/another-id on a reserved host is mock data.
func MockRouter(management, api *mux.Router, store mockHostStore, serve http.HandlerFunc, domain, origin string) (*mux.Router, error) {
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
	public, err := mockOrigin(origin, "."+domain)
	if err != nil {
		return nil, err
	}
	h := mockHosts{suffix: "." + domain, origin: public, store: store, serve: serve}
	if err = h.configureHosts(api); err != nil {
		return nil, err
	}
	api.HandleFunc("/mock-apis", h.change).Methods("POST", "OPTIONS")
	api.HandleFunc("/mock-apis/{project_id}", h.change).Methods("PUT")
	api.Handle("/mock-apis/{project_id}", utils.ProjectReadAccess(store, http.HandlerFunc(h.get))).Methods("GET")

	root := mux.NewRouter().SkipClean(true)
	h.routeAdditionalHosts(root)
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

func (h mockHosts) change(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	actor, ok := utils.PrincipalFromContext(r.Context())
	if !ok || actor.UserID < 1 || actor.Role != "user" && actor.Role != "admin" {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	var id int64
	if r.Method == http.MethodPut {
		var err error
		id, err = strconv.ParseInt(mux.Vars(r)["project_id"], 10, 32)
		if err != nil || id < 1 || r.URL.RawQuery != "" {
			http.Error(w, "invalid mock API update", 400)
			return
		}
	}
	patch, ok := h.definition(json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)))
	if !ok || id == 0 && patch.Name == nil {
		http.Error(w, "invalid mock API definition", 400)
		return
	}
	if id > 0 {
		entry, err := h.store.UpdateMockAPI(r.Context(), actor.UserID, int(id), patch)
		entry.Role = "admin"
		h.respond(r.Context(), w, entry, err, http.StatusOK)
		return
	}
	input := models.MockAPI{Name: *patch.Name}
	if patch.Hostname != nil {
		input.Hostname = *patch.Hostname
	}
	if patch.Description != nil {
		input.Description = *patch.Description
	}
	owner := 0
	if actor.Role == "user" {
		owner = actor.UserID
	}
	entry, err := h.store.CreateMockAPI(r.Context(), input, owner)
	entry.Role = "admin"
	h.respond(r.Context(), w, entry, err, http.StatusCreated)
}

func (h mockHosts) get(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(mux.Vars(r)["project_id"], 10, 32)
	if err != nil || id < 1 {
		http.Error(w, "invalid mock API ID", http.StatusBadRequest)
		return
	}
	entry, err := h.store.MockAPI(r.Context(), int(id))
	entry.Role = utils.ProjectRoleFromContext(r.Context())
	h.respond(r.Context(), w, entry, err, http.StatusOK)
}

func (h mockHosts) respond(ctx context.Context, w http.ResponseWriter, entry models.MockAPI, err error, status int) {
	w.Header().Set("Cache-Control", "no-store")
	if errors.Is(err, storage.ErrConflict) {
		http.Error(w, "mock API name or hostname already in use", http.StatusConflict)
		return
	}
	if errors.Is(err, storage.ErrNotProjectAdmin) {
		http.Error(w, err.Error(), 403)
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "mock API not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "mock API operation failed", http.StatusInternalServerError)
		return
	}
	var destination string
	if db, ok := h.store.(servingStore); ok {
		destination, err = db.ServingHost(ctx, entry.ID)
		if err != nil {
			http.Error(w, "host unavailable", 503)
			return
		}
		if destination != "default" {
			selected, ok := h.destination(destination)
			if !ok {
				h.origin = nil
				h.suffix = ""
			} else {
				h.origin = selected.origin
				h.suffix = "." + selected.Domain
			}
		}
	}
	if entry.Hostname != "" && h.suffix != "" {
		entry.Host = entry.Hostname + h.suffix
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	item := h.resource(entry)
	if len(h.hosts) > 1 || destination != "" && destination != "default" {
		item.MockHost = destination
		item.AvailableHosts = h.hosts
	}
	_ = json.NewEncoder(w).Encode(map[string]mockAPIResource{"mockApi": item})
}

// Read the small envelope token by token so duplicate keys and null cannot
// silently overwrite a previous value or release a host.
func (h mockHosts) definition(dec *json.Decoder) (models.MockAPIUpdate, bool) {
	var patch models.MockAPIUpdate
	take := func(expected any) bool {
		token, err := dec.Token()
		return err == nil && token == expected
	}
	if !take(json.Delim('{')) || !take("mockApi") || !take(json.Delim('{')) || !dec.More() {
		return patch, false
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return patch, false
		}
		token, err := dec.Token()
		value, ok := token.(string)
		if err != nil || !ok || strings.ContainsRune(value, 0) {
			return patch, false
		}
		switch key {
		case "name":
			value = strings.TrimSpace(value)
			if patch.Name != nil || value == "" {
				return patch, false
			}
			patch.Name = &value
		case "description":
			if patch.Description != nil || utf8.RuneCountInString(value) > 4096 {
				return patch, false
			}
			patch.Description = &value
		case "hostname":
			value = strings.ToLower(value)
			if patch.Hostname != nil || value != "" && (!models.ValidMockLabel(value) || !h.fitsHosts(value)) {
				return patch, false
			}
			patch.Hostname = &value
		default:
			return patch, false
		}
	}
	return patch, take(json.Delim('}')) && take(json.Delim('}')) && dec.Decode(&struct{}{}) == io.EOF
}
