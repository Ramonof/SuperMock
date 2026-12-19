package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/directory"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type sourceAccessStore interface {
	SourcePage(ctx context.Context, user int, admin bool, id int, filter string, limit, offset int) ([]models.SourceEntry, int, error)
	SourceSubjects(ctx context.Context, id int) ([]models.SourceSubject, error)
	SetSourceRole(ctx context.Context, source int, kind string, id int, role string) error
	RenameDatabaseSource(ctx context.Context, project int, originalName, newName string) error
}

func (s *Rest) RegisterSourceAccess(r *mux.Router) {
	r.HandleFunc("/data-sources", s.sourceAccess).Methods("GET", "OPTIONS")
	r.HandleFunc("/data-sources/{source_id}", s.sourceAccess).Methods("GET", "PUT", "DELETE", "OPTIONS")
	r.HandleFunc("/data-sources/{source_id}/{action:roles|metadata|data}", s.sourceAccess).Methods("GET", "OPTIONS")
	r.HandleFunc("/data-sources/{source_id}/{action:roles}/{kind:user|team}/{subject_id}", s.sourceAccess).Methods("PUT", "DELETE", "OPTIONS")
}

func (s *Rest) sourceAccess(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	p, ok := utils.PrincipalFromContext(r.Context())
	if !ok || p.Role != "admin" && (p.Role != "user" || p.UserID < 1) {
		http.Error(w, "authentication required", 401)
		return
	}
	s.accessAs(w, r, p)
}

func (s *Rest) accessAs(w http.ResponseWriter, r *http.Request, p utils.Principal) {
	store, ok := s.stubProvider.(sourceAccessStore)
	if !ok {
		http.Error(w, "source directory unavailable", 500)
		return
	}
	vars := mux.Vars(r)
	raw, individual := vars["source_id"]
	var id int64
	var err error
	if individual {
		id, err = strconv.ParseInt(raw, 10, 32)
		if err != nil || id <= 0 {
			http.Error(w, "invalid source ID", 400)
			return
		}
	}
	if !individual {
		listAuthorizedSources(w, r, p, store)
		return
	}
	entries, _, err := store.SourcePage(r.Context(), p.UserID, p.Role == "admin", int(id), "", 0, 0)
	if err != nil {
		http.Error(w, "could not read source access", 500)
		return
	}
	if len(entries) != 1 || entries[0].ID != int(id) {
		http.NotFound(w, r)
		return
	}
	entry := entries[0]
	if vars["action"] == "roles" {
		if entry.Role != "admin" {
			http.Error(w, "source administrator required", 403)
			return
		}
		manageSourceRoles(w, r, store, entry.ID)
		return
	}
	if entry.Role != "admin" && r.Method != "GET" && !(entry.Role == "editor" && r.Method == "PUT") {
		http.Error(w, "insufficient source permissions", 403)
		return
	}
	ctx := models.WithSourceScope(r.Context(), entry.ID)
	if vars["action"] == "data" && entry.Kind == "database" {
		if entry.Role != "admin" {
			http.Error(w, "database export requires source administrator", 403)
			return
		}
		s.exportDatabaseCSV(w, r.WithContext(ctx), entry)
		return
	}
	if r.Method == "GET" && vars["action"] != "data" {
		q, parseErr := url.ParseQuery(r.URL.RawQuery)
		if parseErr != nil {
			http.Error(w, "invalid query", 400)
			return
		}
		if vars["action"] == "metadata" || q.Has("data-view") {
			s.readSourceMetadata(w, r.WithContext(ctx), entry, q)
			return
		}
	}
	r = mux.SetURLVars(r.WithContext(ctx), map[string]string{"project_id": strconv.Itoa(entry.ProjectID), "name": entry.Name})
	if entry.Kind == "csv" {
		s.ManageCSVSources(w, r)
		return
	}
	switch r.Method {
	case "GET":
		s.PreviewDatabaseSource(w, r)
	case "DELETE":
		s.ManageDatabaseSources(w, r)
	case "PUT":
		var change struct {
			Name string `json:"name"`
		}
		if !decodeSourceChange(w, r, &change) || !models.ValidCSVSourceName(change.Name) {
			http.Error(w, "expected a new database source name", 400)
			return
		}
		err = store.RenameDatabaseSource(ctx, entry.ProjectID, entry.Name, change.Name)
		sourceAccessResult(w, r, err)
	default:
		w.WriteHeader(405)
	}
}

func listAuthorizedSources(w http.ResponseWriter, r *http.Request, p utils.Principal, store sourceAccessStore) {
	page, err := directory.Parse(r.URL)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	entries, total, err := store.SourcePage(r.Context(), p.UserID, p.Role == "admin", 0, page.Filter, page.Limit, page.Offset())
	if err != nil {
		http.Error(w, "could not read source access", 500)
		return
	}
	writeJSON(w, directory.Result(page, "dataSources", entries, total))
}

func decodeSourceChange(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil && dec.Decode(new(any)) == io.EOF
}

func manageSourceRoles(w http.ResponseWriter, r *http.Request, store sourceAccessStore, source int) {
	if r.Method == "GET" {
		list, err := store.SourceSubjects(r.Context(), source)
		if err != nil {
			http.Error(w, "could not list users and teams", 500)
			return
		}
		writeJSON(w, list)
		return
	}
	vars := mux.Vars(r)
	id, err := strconv.ParseInt(vars["subject_id"], 10, 32)
	if err != nil || id <= 0 {
		http.Error(w, "invalid subject ID", 400)
		return
	}
	var change struct {
		Role string `json:"role"`
	}
	if r.Method == "PUT" && (!decodeSourceChange(w, r, &change) || change.Role != "viewer" && change.Role != "editor" && change.Role != "admin") {
		http.Error(w, "expected viewer, editor or admin", 400)
		return
	}
	sourceAccessResult(w, r, store.SetSourceRole(r.Context(), source, vars["kind"], int(id), change.Role))
}

func sourceAccessResult(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case errors.Is(err, dbsource.ErrSourceExists), errors.Is(err, dbsource.ErrBindingConflict):
		http.Error(w, err.Error(), 409)
	case err != nil:
		http.Error(w, "source operation failed", 500)
	default:
		w.WriteHeader(204)
	}
}
