package teams

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type Store interface {
	directoryStore
	TeamDirectory(context.Context, int, bool) (models.TeamDirectory, error)
	CreateManagedTeam(context.Context, int, string) (models.Team, error)
	RenameManagedTeam(context.Context, int, int, string) error
	DeleteManagedTeam(context.Context, int, int) error
	ChangeTeamMember(context.Context, int, int, int, string) error
}

func Register(r *mux.Router, store Store) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { manage(w, r, store) })
	r.Handle("/teams", handler).Methods("GET", "POST", "OPTIONS")
	r.Handle("/organisations/{organisation_id}/teams", handler).Methods("GET", "OPTIONS")
	r.Handle("/teams/{team_id}", handler).Methods("GET", "PUT", "DELETE", "OPTIONS")
	r.Handle("/teams/{team_id}/members", handler).Methods("GET", "POST", "OPTIONS").Name("team-members")
	r.Handle("/teams/{team_id}/members/{user_id}", handler).Methods("PUT", "DELETE", "OPTIONS")
}

func manage(w http.ResponseWriter, r *http.Request, store Store) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	principal, ok := utils.PrincipalFromContext(r.Context())
	if !ok || principal.UserID < 1 {
		http.Error(w, "authentication required", 403)
		return
	}
	actor := principal.UserID
	var team, user int
	for key, dest := range map[string]*int{"team_id": &team, "user_id": &user} {
		if raw, ok := mux.Vars(r)[key]; ok {
			id, err := strconv.ParseInt(raw, 10, 32)
			if err != nil || id <= 0 {
				http.Error(w, "invalid team or user ID", 400)
				return
			}
			*dest = int(id)
		}
	}
	ctx := r.Context()
	var result any
	var err error
	status := http.StatusNoContent
	switch {
	case r.Method == http.MethodGet && (team != 0 || mux.Vars(r)["organisation_id"] != ""):
		result, err = readTeam(r, store, team)
		status = http.StatusOK
	case r.Method == http.MethodGet:
		result, err = store.TeamDirectory(ctx, actor, principal.Role == "admin")
		status = http.StatusOK
	case team != 0 && r.Method == http.MethodPost:
		var input struct {
			Member struct {
				ID         string `json:"memberId"`
				Permission string `json:"permissionFriendlyId"`
			} `json:"member"`
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		d.DisallowUnknownFields()
		if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid team membership", 400)
			return
		}
		id, parseErr := strconv.ParseInt(input.Member.ID, 10, 32)
		perm, valid := map[string]string{"team_admin": "admin", "team_member": "member"}[input.Member.Permission]
		if parseErr != nil || id < 1 || !valid {
			http.Error(w, "expected member ID and team_member or team_admin", 400)
			return
		}
		err = store.ChangeTeamMember(ctx, actor, team, int(id), perm)
		status = http.StatusCreated
	case user != 0:
		action := "add"
		if r.Method == http.MethodDelete {
			action = "remove"
		}
		err = store.ChangeTeamMember(ctx, actor, team, user, action)
	case r.Method == http.MethodDelete:
		err = store.DeleteManagedTeam(ctx, actor, team)
	default:
		var input struct {
			Name *string `json:"name"`
			Team *struct {
				Name string `json:"name"`
			} `json:"team"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || (input.Name == nil) == (input.Team == nil) {
			http.Error(w, "invalid team name", 400)
			return
		}
		nested := input.Team != nil
		if nested {
			input.Name = &input.Team.Name
		}
		if strings.IndexFunc(*input.Name, unicode.IsControl) >= 0 {
			http.Error(w, "invalid team name", 400)
			return
		}
		name := strings.TrimSpace(*input.Name)
		if name == "" || utf8.RuneCountInString(name) > 80 {
			http.Error(w, "provide a team name of 1–80 characters", 400)
			return
		}
		if team == 0 {
			var created models.Team
			created, err = store.CreateManagedTeam(ctx, actor, name)
			result = created
			if nested {
				result = map[string]any{"team": teamResource(models.TeamSummary{ID: created.ID, Name: created.Name}, "self")}
			}
			status = http.StatusCreated
		} else {
			err = store.RenameManagedTeam(ctx, actor, team, name)
		}
	}
	switch {
	case errors.Is(err, errInvalidPage):
		http.Error(w, err.Error(), 400)
	case errors.Is(err, storage.ErrNotTeamAdmin):
		http.Error(w, "team administrator required", 403)
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, "team, user or membership not found", 404)
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "team name already exists", 409)
	case err != nil:
		http.Error(w, "team operation failed", 500)
	case result == nil:
		w.WriteHeader(status)
	default:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(result)
	}
}
