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

type tokenStore interface {
	APITokenStatus(context.Context, int) (models.APITokenStatus, error)
	RotateAPIToken(context.Context, int, int64, int64, [32]byte) (models.APITokenStatus, error)
	RevokeAPIToken(context.Context, int, int64) error
}

func RegisterAPITokens(router *mux.Router, store tokenStore) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		principal, ok := utils.PrincipalFromContext(r.Context())
		id := mux.Vars(r)["user_id"]
		if !ok || principal.UserID < 1 || id != "self" && id != strconv.Itoa(principal.UserID) {
			http.Error(w, "only the account owner may manage API tokens", 403)
			return
		}
		var status models.APITokenStatus
		var raw string
		var err error
		switch r.Method {
		case http.MethodPost:
			body := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
			var payload map[string]json.RawMessage
			if e := body.Decode(&payload); e != io.EOF && (e != nil || payload == nil || len(payload) != 0 || body.Decode(new(any)) != io.EOF) {
				http.Error(w, "expected an empty object", 400)
				return
			}
			var digest [32]byte
			raw, digest, err = utils.NewAPIToken()
			if err == nil {
				status, err = store.RotateAPIToken(r.Context(), principal.UserID, principal.OIDCLinkID, principal.APITokenID, digest)
			}
		case http.MethodGet:
			status, err = store.APITokenStatus(r.Context(), principal.UserID)
			if errors.Is(err, sql.ErrNoRows) {
				_, _ = io.WriteString(w, "{}")
				return
			}
		case http.MethodDelete:
			tokenID, e := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
			if e != nil || tokenID < 1 {
				http.Error(w, "expected a token ID", 400)
				return
			}
			if principal.APITokenID != 0 && principal.APITokenID != tokenID {
				http.Error(w, "token changed", 409)
				return
			}
			err = store.RevokeAPIToken(r.Context(), principal.UserID, tokenID)
		default:
			w.WriteHeader(204)
			return
		}
		switch {
		case errors.Is(err, storage.ErrConflict), errors.Is(err, sql.ErrNoRows):
			http.Error(w, "token or identity changed", 409)
		case err != nil:
			http.Error(w, "could not manage API token", 500)
		case r.Method == http.MethodDelete:
			w.WriteHeader(204)
		default:
			_ = json.NewEncoder(w).Encode(struct {
				models.APITokenStatus
				Token string `json:"apiToken,omitempty"`
			}{status, raw})
		}
	}
	router.HandleFunc("/users/{user_id}/regenerate-api-token", handler).Methods("POST", "OPTIONS")
	router.HandleFunc("/users/{user_id}/api-token", handler).Methods("GET", "DELETE", "OPTIONS")
}
