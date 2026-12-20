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
	"os"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type servingStore interface {
	ServingHost(context.Context, int) (string, error)
	MoveMockAPI(context.Context, int, int, string) error
	Organisation(context.Context, string) (models.Organisation, error)
}
type servingHost struct {
	ID     string `json:"id"`
	Domain string `json:"domain"`
	Origin string `json:"origin,omitempty"`
	origin *url.URL
}
type servingHostKey struct{}

func ServingHostID(ctx context.Context) string {
	id, _ := ctx.Value(servingHostKey{}).(string)
	if id == "" {
		return "default"
	}
	return id
}
func (h mockHosts) destination(id string) (servingHost, bool) {
	for _, host := range h.hosts {
		if host.ID == id {
			return host, true
		}
	}
	return servingHost{}, false
}
func (h mockHosts) fitsHosts(label string) bool {
	for _, host := range h.hosts {
		if len(label)+1+len(host.Domain) > 253 {
			return false
		}
	}
	return len(label)+len(h.suffix) <= 253
}
func (h *mockHosts) configureHosts(api *mux.Router) error {
	def := servingHost{ID: "default", Domain: strings.TrimPrefix(h.suffix, "."), origin: h.origin}
	if h.origin != nil {
		def.Origin = h.origin.String()
	}
	h.hosts = []servingHost{def}
	raw := os.Getenv("SUPERMOCK_MOCK_HOSTS")
	if raw != "" {
		for _, entry := range strings.Split(raw, ",") {
			id, address, _ := strings.Cut(strings.TrimSpace(entry), "=")
			u, err := mockOrigin(address, h.suffix)
			invalid := errors.New("invalid or overlapping SUPERMOCK_MOCK_HOSTS")
			if err != nil || u == nil || !models.ValidMockLabel(id) || net.ParseIP(u.Hostname()) != nil || len(u.Hostname()) > 189 {
				return invalid
			}
			domain := strings.ToLower(u.Hostname())
			for _, host := range h.hosts {
				if host.ID == id || host.Domain == domain || strings.HasSuffix(host.Domain, "."+domain) || strings.HasSuffix(domain, "."+host.Domain) {
					return invalid
				}
			}
			if h.origin != nil {
				main := strings.ToLower(h.origin.Hostname())
				if main == domain || strings.HasSuffix(main, "."+domain) {
					return invalid
				}
			}
			h.hosts = append(h.hosts, servingHost{ID: id, Domain: domain, Origin: u.String(), origin: u})
		}
	}
	if _, ok := h.store.(servingStore); ok {
		api.Handle("/mock-apis/{project_id}/host", utils.ProjectAccess(h.store, http.HandlerFunc(h.moveHost))).Methods("PUT", "OPTIONS")
		api.HandleFunc("/organisations/{organisation_id}/mock-hosts", h.hostCatalog).Methods("GET", "OPTIONS")
		api.HandleFunc("/mock-hosts/{host_id}", h.hostCatalog).Methods("GET", "OPTIONS")
	}
	return nil
}

// An alternate domain and all its subdomains are isolated from management.
// Compare the selected host with the assignment in the resolved workspace.
func (h mockHosts) routeAdditionalHosts(root *mux.Router) {
	for _, host := range h.hosts[1:] {
		target := h
		target.suffix = "." + host.Domain
		root.MatcherFunc(func(r *http.Request, _ *mux.RouteMatch) bool {
			name := mockHost(r.Host)
			return name == host.Domain || strings.HasSuffix(name, target.suffix)
		}).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			req := r.WithContext(context.WithValue(r.Context(), servingHostKey{}, host.ID))
			if mockHost(r.Host) == host.Domain {
				if !strings.HasPrefix(req.URL.Path, "/projects/") {
					http.NotFound(w, r)
					return
				}
				target.serve(w, req)
			} else {
				target.route(w, req)
			}
			r.Body = req.Body
		})
	}
}
func (h mockHosts) hostCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	if _, ok := utils.PrincipalFromContext(r.Context()); !ok {
		http.Error(w, "authentication required", 401)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if id := mux.Vars(r)["host_id"]; id != "" {
		host, ok := h.destination(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"mockHost": host})
		return
	}
	_, err := h.store.(servingStore).Organisation(r.Context(), mux.Vars(r)["organisation_id"])
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "organisation unavailable", 503)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"mockHosts": h.hosts})
}

func (h mockHosts) moveHost(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	actor, ok := utils.PrincipalFromContext(r.Context())
	if !ok || utils.ProjectRoleFromContext(r.Context()) != "admin" {
		http.Error(w, "project administrator required", 403)
		return
	}
	id, err := strconv.Atoi(mux.Vars(r)["project_id"])
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	var request struct {
		Host string `json:"mockHost"`
	}
	dec.DisallowUnknownFields()
	if err != nil || id <= 0 || dec.Decode(&request) != nil || dec.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid host request", 400)
		return
	}
	if _, ok = h.destination(request.Host); !ok {
		http.Error(w, "unknown mock host", 422)
		return
	}
	err = h.store.(servingStore).MoveMockAPI(r.Context(), actor.UserID, id, request.Host)
	switch {
	case errors.Is(err, storage.ErrNotProjectAdmin):
		http.Error(w, "project administrator required", 403)
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case err != nil:
		http.Error(w, "could not move mock API", 500)
	default:
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, "{}")
	}
}
