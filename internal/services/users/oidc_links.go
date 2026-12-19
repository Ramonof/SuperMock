package users

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type oidcLinkStore interface {
	OIDCLink(context.Context, int) (models.OIDCLink, error)
	LinkOIDC(context.Context, int, string, string) (models.OIDCLink, error)
	UnlinkOIDC(context.Context, int, int64) error
}

func RegisterOIDCLinks(router *mux.Router, store oidcLinkStore) {
	handler := utils.AdminOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		id, err := strconv.ParseInt(mux.Vars(r)["user_id"], 10, 32)
		if err != nil || id < 1 {
			http.Error(w, "invalid user ID", 400)
			return
		}
		var link models.OIDCLink
		switch r.Method {
		case http.MethodGet:
			link, err = store.OIDCLink(r.Context(), int(id))
		case http.MethodPut:
			var input struct {
				Issuer  string `json:"issuer"`
				Subject string `json:"subject"`
			}
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			d.DisallowUnknownFields()
			if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || !models.ValidIssuer(input.Issuer) || !models.ValidSubject(input.Subject) {
				http.Error(w, "expected an HTTPS issuer and an OIDC subject", 400)
				return
			}
			link, err = store.LinkOIDC(r.Context(), int(id), input.Issuer, input.Subject)
		case http.MethodDelete:
			linkID, e := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
			if e != nil || linkID < 1 {
				http.Error(w, "expected the current link ID", 400)
				return
			}
			err = store.UnlinkOIDC(r.Context(), int(id), linkID)
		}
		switch {
		case errors.Is(err, sql.ErrNoRows):
			http.NotFound(w, r)
		case errors.Is(err, storage.ErrConflict):
			http.Error(w, "account or identity already linked", 409)
		case err != nil:
			http.Error(w, "could not access OIDC identity", 500)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(w).Encode(link)
		}
	}))
	router.Handle("/users/{user_id}/oidc", handler).Methods("GET", "PUT", "DELETE", "OPTIONS")
}
