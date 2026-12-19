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

type auditDestinationStore interface {
	WorkspaceAuditDestination(context.Context) (models.AuditDestination, error)
	CreateAuditDestination(context.Context, models.AuditTarget) (models.AuditDestination, error)
	RequestAuditTest(context.Context, int64) error
	DeleteAuditDestination(context.Context, int64) error
}

func RegisterAuditDestination(router *mux.Router, store auditDestinationStore) {
	handler := utils.AdminOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		var err error
		var dest models.AuditDestination
		status := http.StatusOK
		raw, hasID := mux.Vars(r)["destination_id"]
		if hasID {
			id, e := strconv.ParseInt(raw, 10, 64)
			if e != nil || id < 1 {
				http.Error(w, "invalid destination id", 400)
				return
			}
			if r.Method == http.MethodDelete {
				err = store.DeleteAuditDestination(r.Context(), id)
				status = http.StatusNoContent
			} else {
				err = store.RequestAuditTest(r.Context(), id)
				status = http.StatusAccepted
			}
		} else if r.Method == http.MethodGet {
			dest, err = store.WorkspaceAuditDestination(r.Context())
			if errors.Is(err, sql.ErrNoRows) {
				w.WriteHeader(204)
				return
			}
		} else {
			var target models.AuditTarget
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			d.DisallowUnknownFields()
			if d.Decode(&target) != nil || d.Decode(new(any)) != io.EOF || !target.Valid() {
				http.Error(w, "provide an S3 bucket name and IAM role ARN", 400)
				return
			}
			dest, err = store.CreateAuditDestination(r.Context(), target)
			status = http.StatusCreated
		}
		switch {
		case errors.Is(err, sql.ErrNoRows):
			http.NotFound(w, r)
		case errors.Is(err, storage.ErrConflict):
			http.Error(w, "an audit destination already exists", 409)
		case err != nil:
			http.Error(w, "audit destination unavailable", 503)
		case hasID:
			w.WriteHeader(status)
		default:
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(dest)
		}
	}))
	const base = "/organisations/self/audit-destinations"
	router.Handle(base, handler).Methods("GET", "POST", "OPTIONS")
	router.Handle(base+"/{destination_id}/test", handler).Methods("POST", "OPTIONS")
	router.Handle(base+"/{destination_id}", handler).Methods("DELETE", "OPTIONS")
}
