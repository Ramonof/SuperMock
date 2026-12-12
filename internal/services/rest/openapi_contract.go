package rest

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"

	"SuperStub/internal/domain/models"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/gorilla/mux"
)

type contractStore interface {
	OpenAPIContract(context.Context, int, int64) (models.OpenAPIContract, error)
	PutOpenAPIContract(context.Context, int, models.OpenAPIContract) error
	DeleteOpenAPIContract(context.Context, int) error
}

type cachedContract struct {
	project           int
	revision          int64
	router            routers.Router
	validateResponses bool
}

type contractCache [16]atomic.Pointer[cachedContract]

func compileContract(ctx context.Context, document string, validateResponses bool) (routers.Router, error) {
	loader := openapi3.NewLoader()
	loader.Context = ctx
	doc, err := loader.LoadFromData([]byte(document))
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.0.") {
		return nil, errors.New("expected an OpenAPI 3.0 document")
	}
	if err := doc.Validate(ctx); err != nil {
		return nil, err
	}
	// The mock exposes operation paths under the project URL on its own host.
	doc.Servers = nil
	for _, item := range doc.Paths.Map() {
		item.Servers = nil
		if validateResponses {
			for _, operation := range item.Operations() {
				for _, response := range operation.Responses.Map() {
					for name, header := range response.Value.Headers {
						if header.Value.Schema == nil {
							return nil, fmt.Errorf("response header %q requires a schema for validation", name)
						}
					}
				}
			}
		}
	}
	return gorillamux.NewRouter(doc)
}

func (s *Rest) ManageOpenAPIContract(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "invalid project", 400)
		return
	}
	store, ok := s.stubProvider.(contractStore)
	if !ok {
		http.Error(w, "contract storage unavailable", 500)
		return
	}
	ctx := r.Context()
	switch r.Method {
	case http.MethodGet:
		var contract models.OpenAPIContract
		settings := r.URL.Query().Get("view") == "settings"
		var known int64
		if settings {
			known = -1
		}
		contract, err = store.OpenAPIContract(ctx, project, known)
		if settings && (err == nil || errors.Is(err, sql.ErrNoRows)) {
			writeJSON(w, map[string]bool{"enabled": err == nil, "validateResponses": contract.ValidateResponses})
			return
		}
		if err == nil {
			w.Header().Set("Content-Type", "application/yaml")
			_, _ = io.WriteString(w, contract.Document)
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
	case http.MethodPut:
		scope := r.URL.Query().Get("scope")
		if scope != "" && scope != "requests" && scope != "requests-and-responses" {
			http.Error(w, "unknown validation scope", 400)
			return
		}
		data, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if readErr != nil {
			contractReadError(w, readErr)
			return
		}
		document := string(data)
		if _, err := compileContract(ctx, document, scope == "requests-and-responses"); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		err = store.PutOpenAPIContract(ctx, project, models.OpenAPIContract{Document: document, ValidateResponses: scope == "requests-and-responses"})
	case http.MethodDelete:
		err = store.DeleteOpenAPIContract(ctx, project)
	default:
		http.Error(w, "unsupported method", 405)
		return
	}
	if err != nil {
		http.Error(w, "contract storage unavailable", 500)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Rest) projectContract(ctx context.Context, project int) (*cachedContract, error) {
	store, ok := s.stubProvider.(contractStore)
	if !ok {
		return nil, nil
	}
	slot := &s.contracts[project%len(s.contracts)]
	cached := slot.Load()
	var known int64
	if cached != nil && cached.project == project {
		known = cached.revision
	}
	contract, err := store.OpenAPIContract(ctx, project, known)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if known == contract.Revision && cached != nil {
		return cached, nil
	}
	router, err := compileContract(ctx, contract.Document, contract.ValidateResponses)
	if err != nil {
		return nil, err
	}
	cached = &cachedContract{project, contract.Revision, router, contract.ValidateResponses}
	slot.Store(cached)
	return cached, nil
}

func contractReadError(w http.ResponseWriter, err error) int {
	var size *http.MaxBytesError
	if errors.As(err, &size) {
		http.Error(w, fmt.Sprintf("body exceeds %d bytes", size.Limit), 413)
		return 413
	}
	http.Error(w, "could not read body", 400)
	return 400
}

func (s *Rest) acceptContractRequest(w http.ResponseWriter, r *http.Request, project int, path, escapedPath string) (*openapi3filter.RequestValidationInput, bool) {
	contract, err := s.projectContract(r.Context(), project)
	if err != nil {
		http.Error(w, "could not load OpenAPI contract", 500)
		return nil, false
	}
	if contract == nil {
		return nil, true
	}
	req := r.Clone(r.Context())
	req.URL.Path, req.URL.RawPath = path, escapedPath
	route, params, err := contract.router.FindRoute(req)
	if err == nil {
		if route.Operation.RequestBody != nil && r.Body != nil {
			data, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if readErr != nil {
				s.logContractRejection(r, project, path, contractReadError(w, readErr), readErr)
				return nil, false
			}
			req.Body = io.NopCloser(bytes.NewReader(data))
			r.Body.Close()
			r.Body = io.NopCloser(bytes.NewReader(data))
			media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if len(data) > 0 && (media == "application/json" || strings.HasSuffix(media, "+json")) && !json.Valid(data) {
				err = errors.New("request body is not a complete JSON value")
			}
		}
		if err == nil {
			options := &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc, SkipSettingDefaults: true}
			options.WithCustomSchemaErrorFunc(func(e *openapi3.SchemaError) string { return e.Reason })
			input := &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route, Options: options}
			err = openapi3filter.ValidateRequest(r.Context(), input)
			if err == nil {
				if contract.validateResponses {
					return input, true
				}
				return nil, true
			}
		}
	}
	writeContractError(w, http.StatusBadRequest, err)
	s.logContractRejection(r, project, path, http.StatusBadRequest, err)
	return nil, false
}

func writeContractError(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]any{"code": 103, "title": "OpenAPI schema validation error", "detail": err.Error()}}})
}

func (s *Rest) logContractRejection(r *http.Request, project int, path string, status int, err error) {
	if logger, ok := s.stubProvider.(requestLogger); ok {
		_ = logger.RecordRestRequest(r.Context(), models.RestRequestLog{ProjectID: project, Method: r.Method, Path: path, Status: status, ValidationIssues: models.ValidationIssues{contractIssue("request", err)}})
	}
}
