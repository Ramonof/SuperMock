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
	OpenAPIContract(context.Context, int, int64) (int64, string, error)
	PutOpenAPIContract(context.Context, int, string) error
	DeleteOpenAPIContract(context.Context, int) error
}

type cachedContract struct {
	project  int
	revision int64
	router   routers.Router
}

type contractCache [16]atomic.Pointer[cachedContract]

func compileContract(ctx context.Context, document string) (routers.Router, error) {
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
		var document string
		_, document, err = store.OpenAPIContract(ctx, project, 0)
		if err == nil {
			w.Header().Set("Content-Type", "application/yaml")
			_, _ = io.WriteString(w, document)
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
	case http.MethodPut:
		data, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if readErr != nil {
			contractReadError(w, readErr)
			return
		}
		document := string(data)
		if _, err := compileContract(ctx, document); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		err = store.PutOpenAPIContract(ctx, project, document)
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

func (s *Rest) contractRouter(ctx context.Context, project int) (routers.Router, error) {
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
	revision, document, err := store.OpenAPIContract(ctx, project, known)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if known == revision && cached != nil {
		return cached.router, nil
	}
	router, err := compileContract(ctx, document)
	if err == nil {
		slot.Store(&cachedContract{project, revision, router})
	}
	return router, err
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

func (s *Rest) acceptContractRequest(w http.ResponseWriter, r *http.Request, project int, path, escapedPath string) bool {
	router, err := s.contractRouter(r.Context(), project)
	if err != nil {
		http.Error(w, "could not load OpenAPI contract", 500)
		return false
	}
	if router == nil {
		return true
	}
	req := r.Clone(r.Context())
	req.URL.Path, req.URL.RawPath = path, escapedPath
	route, params, err := router.FindRoute(req)
	if err == nil {
		if route.Operation.RequestBody != nil && r.Body != nil {
			data, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if readErr != nil {
				s.logContractRejection(r, project, path, contractReadError(w, readErr))
				return false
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
			err = openapi3filter.ValidateRequest(r.Context(), &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route, Options: options})
			if err == nil {
				return true
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]any{"code": 103, "title": "OpenAPI schema validation error", "detail": err.Error()}}})
	s.logContractRejection(r, project, path, http.StatusBadRequest)
	return false
}

func (s *Rest) logContractRejection(r *http.Request, project int, path string, status int) {
	if logger, ok := s.stubProvider.(requestLogger); ok {
		_ = logger.RecordRestRequest(r.Context(), models.RestRequestLog{ProjectID: project, Method: r.Method, Path: path, Status: status})
	}
}
