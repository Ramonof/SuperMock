package users

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

func registerWorkspaceUsage(api *mux.Router, store organisationStore) {
	api.HandleFunc("/subscriptions/{subscription_id}/usage", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		actor, ok := utils.PrincipalFromContext(r.Context())
		if !ok {
			http.Error(w, "authentication required", 401)
			return
		}
		// A personal workspace has a single owner, whose login retains role user.
		if actor.Role != "admin" && actor.Workspace == "" {
			http.Error(w, "workspace administrator required", 403)
			return
		}
		if r.URL.RawQuery != "" {
			http.Error(w, "usage covers the current period only", 400)
			return
		}
		usage, err := store.WorkspaceUsage(r.Context(), mux.Vars(r)["subscription_id"])
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "workspace usage unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"usage": usage})
	}).Methods("GET", "OPTIONS")
}
