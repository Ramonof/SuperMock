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
	"strings"
	"unicode/utf8"

	"SuperStub/internal/dbsource"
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
	r.HandleFunc("/data-sources/{source_id}/{action:roles|metadata}", s.sourceAccess).Methods("GET", "OPTIONS")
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
	if r.Method == "GET" {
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
	var filter string
	var limit, page int
	q, parseErr := url.ParseQuery(r.URL.RawQuery)
	if parseErr != nil {
		http.Error(w, "invalid query", 400)
		return
	}
	if q.Has("q") || q.Has("page") || q.Has("limit") {
		filter = q.Get("q")
		limit, page = 20, 1
		if q.Has("limit") {
			limit, _ = strconv.Atoi(q.Get("limit"))
		}
		if q.Has("page") {
			page, _ = strconv.Atoi(q.Get("page"))
		}
		if len(q["q"]) > 1 || len(q["page"]) > 1 || len(q["limit"]) > 1 ||
			len(filter) > 512 || !utf8.ValidString(filter) || strings.ContainsRune(filter, 0) ||
			limit < 1 || limit > 100 || page < 1 || page > 1000000 {
			http.Error(w, "invalid source filter, page (1-1000000) or limit (1-100)", 400)
			return
		}
	}
	offset := (page - 1) * limit
	entries, total, err := store.SourcePage(r.Context(), p.UserID, p.Role == "admin", 0, filter, limit, offset)
	if err != nil {
		http.Error(w, "could not read source access", 500)
		return
	}
	if limit > 0 {
		pages := (total + limit - 1) / limit
		start, end := 0, 0
		if len(entries) > 0 {
			start, end = offset+1, offset+len(entries)
		}
		link := func(number int) string {
			params := url.Values{"page": {strconv.Itoa(number)}, "limit": {strconv.Itoa(limit)}}
			if filter != "" {
				params.Set("q", filter)
			}
			return r.URL.EscapedPath() + "?" + params.Encode()
		}
		links := map[string]string{"self": link(page)}
		if page > 1 {
			links["previous"] = link(page - 1)
		}
		if page < pages {
			links["next"] = link(page + 1)
		}
		writeJSON(w, map[string]any{"dataSources": entries, "links": links, "meta": map[string]int{"page": page, "totalPages": pages, "start": start, "end": end, "total": total}})
		return
	}
	writeJSON(w, entries)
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
