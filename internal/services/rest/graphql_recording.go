package rest

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/graphql"
)

func manageGraphQLRecording(w http.ResponseWriter, r *http.Request, store graphqlSchemaStore, project int) {
	var err error
	switch r.Method {
	case http.MethodGet:
		var state models.GraphQLRuntime
		state, err = store.GraphQLRuntime(r.Context(), project, -1)
		if err == nil {
			writeJSON(w, map[string]bool{"enabled": state.Recording})
			return
		}
	case http.MethodPut:
		body, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
		if readErr != nil {
			contractReadError(w, readErr)
			return
		}
		var setting map[string]*bool
		if json.Unmarshal(body, &setting) != nil || len(setting) != 1 || setting["enabled"] == nil {
			http.Error(w, "expected a boolean enabled setting", 400)
			return
		}
		err = store.PutGraphQLRecording(r.Context(), project, *setting["enabled"])
	default:
		http.Error(w, "use GET or PUT for recording settings", 405)
		return
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, "project has no GraphQL schema", 404)
	case err != nil:
		http.Error(w, "schema storage unavailable", 500)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func captureGraphQLRequest(r *http.Request, body []byte) *models.GraphQLCapture {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		return nil
	}
	query := graphql.RecordingQuery(r, body)
	if query == "" {
		return nil
	}
	projectID, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/projects/"), "/")
	return &models.GraphQLCapture{Query: query, EscapedPath: projectRequestTarget(r.URL, projectID).path}
}

type graphCaptureReader interface {
	ReadGraphQLCapture(context.Context, int, int64) (models.RestRequestLog, *models.GraphQLCapture, error)
}

func (s *Rest) ConvertGraphQLRequest(w http.ResponseWriter, r *http.Request) {
	project, id, ok := journalEntryIDs(w, r)
	if !ok {
		return
	}
	store, ok := s.stubProvider.(graphCaptureReader)
	if !ok {
		http.Error(w, "request logging unavailable", 500)
		return
	}
	entry, capture, err := store.ReadGraphQLCapture(r.Context(), project, id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "failed to read recorded call", 500)
		return
	}
	if capture == nil {
		http.Error(w, "this request has no recorded GraphQL exchange", 409)
		return
	}
	stub, err := recordedGraphQLStub(entry, capture)
	if err != nil {
		http.Error(w, "recorded exchange cannot be converted", 422)
		return
	}
	saved, err := s.stubSaver.SaveStub(r.Context(), stub)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, saved)
}

func recordedGraphQLStub(entry models.RestRequestLog, c *models.GraphQLCapture) (models.RestStub, error) {
	priority := int32(1)
	stub := models.RestStub{Name: fmt.Sprintf("GraphQL request %d", entry.ID), ProjectId: entry.ProjectID,
		Method: entry.Method, Path: entry.Path, ResponseStatus: entry.Status, Type: "text", ResponseBody: string(c.Body),
		Priority: &priority, RequestConditions: &models.RequestConditions{}}
	matcher, err := graphql.NewMatcher(c.Query)
	if err != nil {
		return stub, err
	}
	stub.RequestConditions.GraphQLQuery = matcher
	if entry.Path == "/" || entry.Path != c.EscapedPath || strings.ContainsAny(entry.Path, "{}") {
		rule, err := models.NewURLPattern(regexp.QuoteMeta(c.EscapedPath), true)
		if err != nil {
			return stub, err
		}
		stub.Path, stub.RequestConditions.URL = anyURL, rule
	}
	if !utf8.Valid(c.Body) || bytes.IndexByte(c.Body, 0) >= 0 {
		stub.Type, stub.ResponseBody = "base64", base64.StdEncoding.EncodeToString(c.Body)
	} else if json.Valid(c.Body) {
		stub.Type = "json"
	}
	if c.ContentType != "" {
		headers, _ := json.Marshal(map[string]string{"Content-Type": c.ContentType})
		stub.ResponseHeaders = string(headers)
	}
	return stub, validateRestStub(stub)
}
