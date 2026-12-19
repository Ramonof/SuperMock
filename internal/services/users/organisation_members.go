package users

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"SuperStub/internal/directory"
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
		if r.Method == http.MethodDelete {
			deleteMember(w, r, store.DeleteRegularUser)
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
	router.Handle(base+"/members/{user_id}", handle).Methods("DELETE", "OPTIONS")
}
