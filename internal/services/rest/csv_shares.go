package rest

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"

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

func (s *Rest) ManageCSVSourceShares(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	vars := mux.Vars(r)
	project, err := strconv.Atoi(vars["project_id"])
	name, owned := vars["name"]
	if err != nil || project < 1 || owned && !models.ValidCSVSourceName(name) {
		http.Error(w, "invalid project or CSV source", 400)
		return
	}
	store, ok := s.stubProvider.(csvShareStore)
	if !ok {
		http.Error(w, "CSV sharing unavailable", 500)
		return
	}
	var result any
	switch r.Method {
	case http.MethodGet:
		if owned {
			result, err = store.CSVSourceRecipients(r.Context(), project, name)
		} else {
			result, err = store.ListSharedCSVSources(r.Context(), project)
		}
	case http.MethodPut, http.MethodDelete:
		recipient, parseErr := strconv.ParseInt(vars["recipient_id"], 10, 32)
		if !owned || parseErr != nil || recipient < 1 || int(recipient) == project {
			http.Error(w, "expected a different recipient project", 400)
			return
		}
		err = store.SetCSVSourceShare(r.Context(), project, name, int(recipient), r.Method == http.MethodPut)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "CSV sharing failed", 500)
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, result)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}
