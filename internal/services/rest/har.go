package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type harEntry struct {
	Request  struct{ Method, URL string }
	Response struct {
		Status  int
		Content struct {
			MimeType, Encoding string
			Text               *string
			Size               int
		}
	}
}

func (entry harEntry) stub(project int) (models.RestStub, error) {
	u, err := url.Parse(entry.Request.URL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return models.RestStub{}, errors.New("expected an absolute HTTP URL")
	}
	values, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return models.RestStub{}, errors.New("invalid URL query")
	}
	query := map[string]string{}
	for key, vs := range values {
		if len(vs) != 1 {
			return models.RestStub{}, errors.New("multiple values for one query parameter are unsupported")
		}
		query[key] = vs[0]
	}
	status := entry.Response.Status
	if status < 200 || status > 599 {
		return models.RestStub{}, errors.New("expected a completed HTTP response")
	}
	content := entry.Response.Content
	body := ""
	if content.Text != nil {
		body = *content.Text
	} else if content.Size != 0 {
		return models.RestStub{}, errors.New("archive omits the recorded response body")
	}
	kind := "text"
	switch content.Encoding {
	case "base64":
		kind = "base64"
	case "":
	default:
		return models.RestStub{}, errors.New("unknown response encoding")
	}
	headers := map[string]string{}
	if content.MimeType != "" {
		headers["Content-Type"] = content.MimeType
	}
	headerJSON, _ := json.Marshal(headers)
	queryJSON, _ := json.Marshal(query)
	stub := models.RestStub{Name: entry.Request.Method + " " + u.RequestURI(), ProjectId: project, Method: entry.Request.Method, Path: u.Path, ResponseBody: body, Type: kind, ResponseStatus: status, ResponseHeaders: string(headerJSON), QueryParams: string(queryJSON), ResponseSequence: "[]"}
	return stub, validateRestStub(stub)
}

func (service *Rest) ImportHAR(w http.ResponseWriter, r *http.Request) {
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "invalid project", 400)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 5<<20))
	if err != nil {
		http.Error(w, "cannot read HAR (5 MiB maximum)", 413)
		return
	}
	var archive struct{ Log struct{ Entries []harEntry } }
	if json.Unmarshal(data, &archive) != nil || archive.Log.Entries == nil {
		http.Error(w, "expected a HAR log with entries", 400)
		return
	}
	stubs := make([]models.RestStub, 0, len(archive.Log.Entries))
	seen := map[string]bool{}
	for i, entry := range archive.Log.Entries {
		stub, err := entry.stub(project)
		if err != nil {
			http.Error(w, fmt.Sprintf("HAR entry %d: %v", i+1, err), 400)
			return
		}
		key := strings.Join([]string{stub.Method, stub.Path, stub.QueryParams}, "\x00")
		if seen[key] {
			http.Error(w, fmt.Sprintf("HAR entry %d repeats a route", i+1), 409)
			return
		}
		seen[key] = true
		stubs = append(stubs, stub)
	}
	service.saveImportedStubs(w, r, stubs)
}

func (service *Rest) saveImportedStubs(w http.ResponseWriter, r *http.Request, stubs []models.RestStub) {
	saver, ok := service.stubSaver.(StubBatchSaver)
	if !ok {
		http.Error(w, "batch import unavailable", 500)
		return
	}
	if err := saver.SaveStubs(r.Context(), stubs); err != nil {
		if errors.Is(err, models.ErrUnknownRateLimit) {
			http.Error(w, err.Error(), 400)
		} else if errors.Is(err, storage.ErrConflict) {
			http.Error(w, "an imported route or name already exists", 409)
		} else {
			http.Error(w, "failed to import stubs", 500)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"imported": len(stubs)})
}
