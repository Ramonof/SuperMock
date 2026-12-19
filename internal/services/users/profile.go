package users

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"SuperStub/internal/directory"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

func (s *Service) Profile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	principal, ok := utils.PrincipalFromContext(r.Context())
	if !ok || principal.UserID <= 0 {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	vars := mux.Vars(r)
	raw := vars["user_id"]
	if raw == "self" && vars["collection"] == "" {
		w.Header().Set("Location", "/api/v1/users/"+strconv.Itoa(principal.UserID))
		w.WriteHeader(http.StatusTemporaryRedirect)
		return
	}
	if raw == "self" {
		raw = strconv.Itoa(principal.UserID)
	}
	id, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || id < 1 {
		http.Error(w, "invalid user ID", http.StatusBadRequest)
		return
	}
	user := models.User{ID: principal.UserID, Username: principal.Username, Role: principal.Role}
	if int(id) != principal.UserID {
		if principal.Role != "admin" {
			http.Error(w, "administrator role required", http.StatusForbidden)
			return
		}
		user, err = s.store.UserByID(r.Context(), int(id))
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "failed to read user", http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if vars["collection"] == "data-sources" {
		page, err := directory.Paginated(r.URL)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		entries, total, err := s.store.SourcePage(r.Context(), user.ID, user.Role == "admin", 0, page.Filter, page.Limit, page.Offset())
		if err != nil {
			http.Error(w, "could not list accessible data sources", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(directory.Result(page, "dataSources", entries, total))
		return
	}
	if vars["collection"] == "apis" {
		s.projects(w, r, user.ID)
		return
	}
	if vars["collection"] == "teams" {
		page, err := directory.Parse(r.URL)
		if err != nil || r.URL.Query().Has("page") || r.URL.Query().Has("limit") {
			http.Error(w, "expected an optional team name filter", http.StatusBadRequest)
			return
		}
		teams, err := s.store.UserTeams(r.Context(), user.ID, page.Filter)
		if err != nil {
			http.Error(w, "failed to read team memberships", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"teams": teams})
		return
	}
	_ = json.NewEncoder(w).Encode(user)
}
