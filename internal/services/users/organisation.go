package users

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type organisationStore interface {
	WorkspaceUsage(context.Context, string) (models.WorkspaceUsage, error)
	SetWorkspaceRole(context.Context, int, int, string) error
	OrganisationMembers(context.Context, string, int, int) ([]models.OrganisationMember, int, error)
	RemoveOrganisationMember(context.Context, int, int) error
	Organisation(context.Context, string) (models.Organisation, error)
	RenameOrganisation(context.Context, string, string) (models.Organisation, error)
}

func RegisterOrganisation(router *mux.Router, store organisationStore) {
	registerOrganisationMembers(router, store)
	registerWorkspaceUsage(router, store)
	router.HandleFunc("/organisations/{organisation_id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		p, ok := utils.PrincipalFromContext(r.Context())
		if !ok {
			http.Error(w, "authentication required", 401)
			return
		}
		id := mux.Vars(r)["organisation_id"]
		var org models.Organisation
		var err error
		if r.Method == http.MethodPut {
			if p.Role != "admin" {
				http.Error(w, "workspace administrator required", 403)
				return
			}
			var in struct {
				Organisation struct {
					Name string `json:"name"`
				} `json:"organisation"`
			}
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			d.DisallowUnknownFields()
			if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF {
				http.Error(w, "invalid organisation", 400)
				return
			}
			name := strings.TrimSpace(in.Organisation.Name)
			if name == "" || utf8.RuneCountInString(name) > 120 || strings.IndexFunc(in.Organisation.Name, unicode.IsControl) >= 0 {
				http.Error(w, "provide an organisation name of 1 to 120 characters", 400)
				return
			}
			org, err = store.RenameOrganisation(r.Context(), id, name)
		} else {
			org, err = store.Organisation(r.Context(), id)
		}
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "could not access organisation", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]models.Organisation{"organisation": org})
	}).Methods("GET", "PUT", "OPTIONS")
}
