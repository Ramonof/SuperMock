package project

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type mockAPIDeleter interface {
	DeleteMockAPI(context.Context, int, int) error
}

func RegisterMockAPIDeletion(router *mux.Router, store mockAPIDeleter) {
	router.HandleFunc("/mock-apis/{project_id}", DeleteMockAPI(store)).Methods("DELETE", "OPTIONS")
}

func DeleteMockAPI(store mockAPIDeleter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		actor, ok := utils.PrincipalFromContext(r.Context())
		if !ok || actor.UserID < 1 {
			http.Error(w, "authentication required", 401)
			return
		}
		id, err := strconv.ParseInt(mux.Vars(r)["project_id"], 10, 32)
		if err != nil || id < 1 {
			http.Error(w, "invalid mock API ID", 400)
			return
		}
		err = store.DeleteMockAPI(r.Context(), actor.UserID, int(id))
		switch {
		case errors.Is(err, storage.ErrNotProjectAdmin):
			http.Error(w, err.Error(), 403)
		case errors.Is(err, sql.ErrNoRows):
			http.NotFound(w, r)
		case err != nil:
			http.Error(w, "could not delete mock API", 500)
		default:
			w.WriteHeader(204)
		}
	}
}
