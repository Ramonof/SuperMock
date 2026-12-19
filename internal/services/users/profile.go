package users

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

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
	raw := mux.Vars(r)["user_id"]
	if raw == "self" {
		w.Header().Set("Location", "/api/v1/users/"+strconv.Itoa(principal.UserID))
		w.WriteHeader(http.StatusTemporaryRedirect)
		return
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
	_ = json.NewEncoder(w).Encode(user)
}
