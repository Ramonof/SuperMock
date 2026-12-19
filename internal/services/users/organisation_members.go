package users

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"SuperStub/internal/directory"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

func registerOrganisationMembers(router *mux.Router, store organisationStore) {
	const base = "/organisations/{organisation_id}"
	handle := utils.AdminOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		org, err := store.Organisation(r.Context(), mux.Vars(r)["organisation_id"])
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "organisation unavailable", 503)
			return
		}
		if r.Method == http.MethodPut {
			setWorkspaceRole(w, r, store)
			return
		}
		if r.Method == http.MethodDelete {
			id, err := strconv.ParseInt(mux.Vars(r)["user_id"], 10, 32)
			if err != nil || id < 1 {
				http.Error(w, "invalid member ID", 400)
				return
			}
			actor, _ := utils.PrincipalFromContext(r.Context())
			switch err = store.RemoveOrganisationMember(r.Context(), actor.UserID, int(id)); {
			case errors.Is(err, sql.ErrNoRows):
				http.NotFound(w, r)
			case errors.Is(err, storage.ErrConflict):
				http.Error(w, "make the administrator a member first", 409)
			case errors.Is(err, storage.ErrNotWorkspaceAdmin):
				http.Error(w, "workspace administrator required", 403)
			case err != nil:
				http.Error(w, "could not remove member", 503)
			default:
				w.WriteHeader(204)
			}
			return
		}
		p, err := directory.Paginated(r.URL)
		if err != nil {
			http.Error(w, "invalid pagination", 400)
			return
		}
		list, total, err := store.OrganisationMembers(r.Context(), p.Filter, p.Limit, p.Offset())
		if err != nil {
			http.Error(w, "could not list members", 503)
			return
		}
		for i, m := range list {
			user := "/api/v1/users/" + strconv.Itoa(m.ID)
			list[i].Links = map[string]string{"self": user, "teams": user + "/teams", "mockApis": user + "/apis",
				"dataSources": user + "/data-sources", "organisation": "/api/v1/organisations/" + org.ID}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(directory.Result(p, "users", list, total))
	}))
	router.Handle(base+"/users", handle).Methods("GET", "OPTIONS")
	router.Handle(base+"/members/{user_id}/role", handle).Methods("PUT", "OPTIONS")
	router.Handle(base+"/members/{user_id}", handle).Methods("DELETE", "OPTIONS")
}

func setWorkspaceRole(w http.ResponseWriter, r *http.Request, store organisationStore) {
	id, err := strconv.ParseInt(mux.Vars(r)["user_id"], 10, 32)
	if err != nil || id < 1 {
		http.Error(w, "invalid member ID", 400)
		return
	}
	var input struct {
		Role string `json:"role"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid role request", 400)
		return
	}
	role, ok := map[string]string{"organisation_admin": "admin", "organisation_member": "user"}[input.Role]
	if !ok {
		http.Error(w, "expected organisation_admin or organisation_member", 400)
		return
	}
	p, _ := utils.PrincipalFromContext(r.Context())
	err = store.SetWorkspaceRole(r.Context(), p.UserID, int(id), role)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case errors.Is(err, storage.ErrNotWorkspaceAdmin):
		http.Error(w, err.Error(), 403)
	case errors.Is(err, storage.ErrLastWorkspaceAdmin):
		http.Error(w, err.Error(), 409)
	case err != nil:
		http.Error(w, "could not change workspace role", 503)
	default:
		w.WriteHeader(204)
	}
}
