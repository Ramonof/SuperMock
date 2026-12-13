package rest

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type sharedCSVReader interface {
	SharedCSVContents(context.Context, int, int, string) (models.CSVSourceData, error)
}
type csvShareStore interface {
	CSVSourceRecipients(context.Context, int, string) ([]int64, error)
	SetCSVSourceShare(context.Context, int, string, int, bool) error
	ListSharedCSVSources(context.Context, int) ([]models.CSVSourceInfo, error)
}

type databaseShareStore interface {
	DatabaseSourceRecipients(context.Context, int, string) ([]int64, error)
	SetDatabaseSourceShare(context.Context, int, string, int, bool) error
	ListSharedDatabaseSources(context.Context, int) ([]dbsource.SharedTable, error)
}

func sourceShareRequest(w http.ResponseWriter, r *http.Request) (project int, name string, owned, ready bool) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return 0, "", false, false
	}
	vars := mux.Vars(r)
	project, err := strconv.Atoi(vars["project_id"])
	name, owned = vars["name"]
	if err != nil || project < 1 || owned && !models.ValidCSVSourceName(name) {
		http.Error(w, "invalid project or source", 400)
		return 0, "", false, false
	}
	return project, name, owned, true
}

func (s *Rest) ManageDatabaseSourceShares(w http.ResponseWriter, r *http.Request) {
	project, name, owned, ready := sourceShareRequest(w, r)
	if !ready {
		return
	}
	store, ok := s.stubProvider.(databaseShareStore)
	if !ok {
		http.Error(w, "database sharing unavailable", 500)
		return
	}
	manageSourceShares(w, r, project, name, owned, store.DatabaseSourceRecipients, store.SetDatabaseSourceShare, store.ListSharedDatabaseSources)
}

func (s *Rest) ManageCSVSourceShares(w http.ResponseWriter, r *http.Request) {
	project, name, owned, ready := sourceShareRequest(w, r)
	if !ready {
		return
	}
	store, ok := s.stubProvider.(csvShareStore)
	if !ok {
		http.Error(w, "CSV sharing unavailable", 500)
		return
	}
	manageSourceShares(w, r, project, name, owned, store.CSVSourceRecipients, store.SetCSVSourceShare, store.ListSharedCSVSources)
}

func manageSourceShares[T any](w http.ResponseWriter, r *http.Request, project int, name string, owned bool,
	recipients func(context.Context, int, string) ([]int64, error),
	setShare func(context.Context, int, string, int, bool) error,
	listShared func(context.Context, int) ([]T, error)) {
	var result any
	var err error
	switch r.Method {
	case http.MethodGet:
		if owned {
			result, err = recipients(r.Context(), project, name)
		} else {
			result, err = listShared(r.Context(), project)
		}
	case http.MethodPut, http.MethodDelete:
		recipient, parseErr := strconv.ParseInt(mux.Vars(r)["recipient_id"], 10, 32)
		if !owned || parseErr != nil || recipient < 1 || int(recipient) == project {
			http.Error(w, "expected a different recipient project", 400)
			return
		}
		err = setShare(r.Context(), project, name, int(recipient), r.Method == http.MethodPut)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "source sharing failed", 500)
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, result)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}
