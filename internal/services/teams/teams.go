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
	TeamDirectory(context.Context) (models.TeamDirectory, error)
	SaveTeam(context.Context, int, string) (models.Team, error)
	DeleteTeam(context.Context, int) error
	SetTeamMember(context.Context, int, int, bool) error
}

func Register(r *mux.Router, store Store) {
	handler := utils.AdminOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { manage(w, r, store) }))
	r.Handle("/teams", handler).Methods("GET", "POST", "OPTIONS")
	r.Handle("/teams/{team_id}", handler).Methods("PUT", "DELETE", "OPTIONS")
	r.Handle("/teams/{team_id}/members/{user_id}", handler).Methods("PUT", "DELETE", "OPTIONS")
}

func manage(w http.ResponseWriter, r *http.Request, store Store) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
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
	case r.Method == http.MethodGet:
		result, err = store.TeamDirectory(ctx)
		status = http.StatusOK
	case user != 0:
		err = store.SetTeamMember(ctx, team, user, r.Method == http.MethodPut)
	case r.Method == http.MethodDelete:
		err = store.DeleteTeam(ctx, team)
	default:
		var input struct {
			Name string `json:"name"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || strings.IndexFunc(input.Name, unicode.IsControl) >= 0 {
			http.Error(w, "invalid team name", 400)
			return
		}
		name := strings.TrimSpace(input.Name)
		if name == "" || utf8.RuneCountInString(name) > 80 {
			http.Error(w, "provide a team name of 1–80 characters", 400)
			return
		}
		result, err = store.SaveTeam(ctx, team, name)
		if team == 0 {
			status = http.StatusCreated
		}
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, "team, user or membership not found", 404)
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "team name already exists", 409)
	case err != nil:
		http.Error(w, "team operation failed", 500)
	case status == http.StatusNoContent:
		w.WriteHeader(status)
	default:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(result)
	}
}
