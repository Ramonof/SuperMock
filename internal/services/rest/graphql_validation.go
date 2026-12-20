package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/graphql"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

type graphValidation struct {
	capture *models.GraphQLCapture
	mode    string
	op      *graphql.PreparedOperation
}

func graphRoute(path string, candidates []models.RestStub) bool {
	if path == "/" || path == "/graphql" {
		return true
	}
	for _, stub := range candidates {
		if c := stub.RequestConditions; c != nil && c.GraphQLQuery != nil {
			return true
		}
	}
	return false
}

func (s *Rest) acceptGraphQL(w http.ResponseWriter, r *http.Request, project int, path string, discover bool, check *contractCheck) (*graphSchemaEntry, bool) {
	if discover {
		if r.Method == http.MethodGet {
			if r.URL.Query().Get("query") == "" {
				return nil, true
			}
		} else if r.Body == nil || r.Body == http.NoBody {
			return nil, true
		}
	}
	entry, err := s.projectGraphQL(r.Context(), project)
	if err != nil {
		http.Error(w, "schema storage unavailable", 500)
		return nil, false
	}
	if entry == nil || !discover && entry.mode == "off" && !entry.recording {
		return entry, true
	}
	var body []byte
	if r.Method != http.MethodGet && r.Body != nil {
		copy := r.Clone(r.Context())
		err = prepareContractBody(r, copy)
		if err == nil {
			body, err = io.ReadAll(copy.Body)
		}
	}
	// A REST search parameter named "query" is not sufficient to
	// opt into GraphQL validation, journaling or response generation.
	if discover && (err != nil || !graphql.HasOperation(r, body)) {
		return nil, true
	}
	if entry.recording && err == nil {
		check.graph.capture = captureGraphQLRequest(r, body)
	}
	if entry.mode == "off" {
		return entry, true
	}
	check.graph.mode = entry.mode
	if err == nil {
		check.graph.op, err = graphql.Prepare(entry.schema, r, body)
	}
	if err == nil {
		return entry, true
	}
	check.addGraphIssue("request", err)
	if entry.mode == "soft" {
		return entry, true
	}
	status := 400
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		status = 413
	}
	if errors.Is(err, graphql.ErrGetMutation) {
		w.Header().Set("Allow", "POST")
		status = 405
	}
	response := &responseStatusWriter{ResponseWriter: w, validation: *check}
	graphFailure(response, status, err)
	if logger, ok := s.journalLogger(r); ok {
		_ = logger.RecordRestRequest(r.Context(), models.RestRequestLog{ProjectID: project, Method: r.Method, Path: path, Status: status, ValidationIssues: check.issues, GraphQLCapture: response.validation.graph.capture})
	}
	return entry, false
}

func (c *contractCheck) addGraphIssue(direction string, err error) {
	item := models.ValidationIssue{HTTPMessage: direction, Within: "GraphQL", Rule: "invalid " + direction}
	var resp *graphql.ResponseIssue
	var query *gqlerror.Error
	switch {
	case errors.As(err, &resp):
		item.Rule = resp.Rule
		item.Field = diagnosticLabel(resp.Path)
	case errors.As(err, &query):
		if query.Rule != "" {
			item.Rule = query.Rule
		} else {
			item.Rule = "invalid operation"
		}
		if len(query.Locations) > 0 {
			item.Field = fmt.Sprintf("line %d, column %d", query.Locations[0].Line, query.Locations[0].Column)
		}
	default:
		item.Rule = diagnosticLabel(err.Error())
	}
	c.issues = append(c.issues, item)
}

func graphFailure(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"errors": []map[string]string{{"message": err.Error()}}})
}
