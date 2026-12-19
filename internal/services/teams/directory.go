package teams

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"SuperStub/internal/directory"
	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

var errInvalidPage = errors.New("invalid pagination")

type directoryStore interface {
	Organisation(context.Context, string) (models.Organisation, error)
	TeamPage(context.Context, string, int, int) ([]models.TeamSummary, int, error)
	TeamByID(context.Context, int) (models.TeamSummary, error)
	TeamRoster(context.Context, int) ([]models.TeamRosterEntry, error)
}

func teamResource(team models.TeamSummary, org string) map[string]any {
	id := strconv.Itoa(team.ID)
	self := "/api/v1/teams/" + id
	return map[string]any{"id": id, "name": team.Name, "links": map[string]string{
		"self": self, "organisation": "/api/v1/organisations/" + org, "members": self + "/members",
	}}
}

func readTeam(r *http.Request, store directoryStore, id int) (any, error) {
	ctx := r.Context()
	orgID := mux.Vars(r)["organisation_id"]
	if orgID != "" {
		p, err := directory.Paginated(r.URL)
		if err != nil {
			return nil, errInvalidPage
		}
		org, err := store.Organisation(ctx, orgID)
		if err != nil {
			return nil, err
		}
		teams, total, err := store.TeamPage(ctx, p.Filter, p.Limit, p.Offset())
		if err != nil {
			return nil, err
		}
		entries := make([]map[string]any, 0, len(teams))
		for _, team := range teams {
			entries = append(entries, teamResource(team, org.ID))
		}
		return directory.Result(p, "teams", entries, total), nil
	}
	if mux.CurrentRoute(r).GetName() == "team-members" {
		members, err := store.TeamRoster(ctx, id)
		return map[string]any{"members": members}, err
	}
	team, err := store.TeamByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"team": teamResource(team, "self")}, nil
}
