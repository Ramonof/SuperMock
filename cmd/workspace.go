package app

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"

	"SuperStub/internal/services/project"
	"SuperStub/internal/services/rest"
	"SuperStub/internal/storage/postgresql"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type workspaceHTTP struct {
	management http.Handler
	mocks      *rest.Rest
}

// Only the outer router handles public login and invitations. Private API
// routers are reached exclusively through the revalidated session middleware.
func newWorkspaceHTTP(router *mux.Router, root *postgresql.Storage, grpcPort int) *mux.Router {
	domain := os.Getenv("SUPERMOCK_MOCK_DOMAIN")
	origin := os.Getenv("SUPERMOCK_MOCK_ORIGIN")
	primary := rest.New(nil, root, root, root, root)
	rest.RegisterSandboxes(router)
	var mu sync.Mutex
	private := make(map[*postgresql.Storage]workspaceHTTP)
	services := func(store *postgresql.Storage) workspaceHTTP {
		mu.Lock()
		defer mu.Unlock()
		if cached, ok := private[store]; ok {
			return cached
		}
		mocks := rest.New(nil, store, store, store, store)
		management := mux.NewRouter()
		api := management.PathPrefix("/api/v1").Subrouter()
		registerWorkspaceAPI(api, store, grpcPort, mocks)
		mocks.RegisterAPITemplates(api, domain)
		mocks.RegisterMappings(api, store)
		mocks.RegisterWireSettings(api, store)
		gateway, err := project.MockRouter(management, api, store, mocks.ServeJournaledStub, domain, origin)
		if err != nil {
			panic(err)
		} // already validated on the primary router
		registerOperationCatalog(api)
		private[store] = workspaceHTTP{gateway, mocks}
		return private[store]
	}
	personal := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor, _ := utils.PrincipalFromContext(r.Context())
		child, err := root.PersonalWorkspace(r.Context(), actor.Workspace)
		if err != nil {
			http.Error(w, "workspace unavailable", 503)
			return
		}
		services(child).management.ServeHTTP(w, r)
	})
	public := func(documentation bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			raw := mux.Vars(r)["project_id"]
			if !documentation {
				path, ok := strings.CutPrefix(r.URL.Path, "/projects/")
				if !ok {
					http.NotFound(w, r)
					return
				}
				raw, _, _ = strings.Cut(path, "/")
			}
			id, err := strconv.ParseInt(raw, 10, 32)
			if err != nil || id < 1 {
				http.NotFound(w, r)
				return
			}
			store, err := root.ProjectWorkspace(r.Context(), int(id))
			if errors.Is(err, sql.ErrNoRows) {
				http.NotFound(w, r)
				return
			}
			if err != nil {
				http.Error(w, "workspace unavailable", 503)
				return
			}
			if !documentation {
				assigned, lookupErr := store.ServingHost(r.Context(), int(id))
				if lookupErr != nil {
					http.Error(w, "mock host unavailable", 503)
					return
				}
				if assigned != project.ServingHostID(r.Context()) {
					http.NotFound(w, r)
					return
				}
			}
			mocks := primary
			if store != root {
				mocks = services(store).mocks
			}
			if documentation {
				var auth utils.ProjectAuthorizer
				if store == root {
					auth = root
				}
				mocks.ServeOpenAPIDocumentation(w, r, auth)
				return
			}
			mocks.ServeJournaledStub(w, r)
		}
	}
	router.HandleFunc("/api/v1/public/openapi/{project_id}", public(true)).Methods("GET", "HEAD")
	// A browser presenting an SSO bearer token preflights before reading the page.
	router.HandleFunc("/api/v1/public/openapi/{project_id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }).Methods("OPTIONS")
	api := router.PathPrefix("/api/v1").Subrouter()
	api.Use(utils.WorkspaceAuthMiddleware(personal))
	registerWorkspaceAPI(api, root, grpcPort, primary)
	primary.RegisterAPITemplates(api, domain)
	primary.RegisterMappings(api, root)
	primary.RegisterWireSettings(api, root)
	serve := public(false)
	router.PathPrefix("").Subrouter().NotFoundHandler = serve
	gateway, err := project.MockRouter(router, api, root, serve, domain, origin)
	if err != nil {
		panic(err)
	}
	registerOperationCatalog(api)
	return gateway
}

func grpcWorkspace(ctx context.Context, root *postgresql.Storage) (*postgresql.Storage, error) {
	id, err := grpcProjectID(ctx)
	if err != nil || id == 0 {
		return root, err
	}
	return root.ProjectWorkspace(ctx, id)
}
