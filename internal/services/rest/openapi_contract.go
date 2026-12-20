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
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/openapimatch"
	"SuperStub/internal/storage"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/gorilla/mux"
)

type contractStore interface {
	OpenAPIContract(context.Context, int, int64) (models.OpenAPIContract, error)
	PutOpenAPIContract(context.Context, int, models.OpenAPIContract, *int64, models.OpenAPIStubGeneration) error
	DeleteOpenAPIContract(context.Context, int, *int64) error
}

type cachedContract struct {
	warn              func(string)
	project           int
	revision          int64
	router            routers.Router
	validateResponses bool
	soft              bool
	errorMedia        contractMediaIndex
}

type contractCache [16]atomic.Pointer[cachedContract]

func compileContract(ctx context.Context, document string, validateResponses bool) (routers.Router, error) {
	loader := openapi3.NewLoader()
	loader.Context = ctx
	doc, err := loader.LoadFromData([]byte(document))
	if err != nil {
		return nil, err
	}
	if !openapimatch.SupportedVersion(doc.OpenAPI) || doc.Paths == nil {
		return nil, errors.New("expected an OpenAPI 3.0 or 3.1 document with paths")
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
	// URL.Query silently drops malformed values. Losing a revision or
	// a portal security option would change the meaning of a write.
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "invalid contract query", 400)
		return
	}
	var revision *int64
	if r.Method == http.MethodPut || r.Method == http.MethodDelete {
		if raw, exists := params["revision"]; exists {
			value, parseErr := strconv.ParseInt(raw[0], 10, 64)
			if len(raw) != 1 || parseErr != nil || value < 0 || value == 0 && r.Method == http.MethodDelete {
				http.Error(w, "invalid contract revision", http.StatusBadRequest)
				return
			}
			revision = &value
		}
	}
	switch r.Method {
	case http.MethodGet:
		var contract models.OpenAPIContract
		settings := params.Get("view") == "settings"
		var known int64
		if settings {
			known = -1
		}
		contract, err = store.OpenAPIContract(ctx, project, known)
		if params.Get("view") == "operations" {
			w.Header().Set("Cache-Control", "no-store")
			if errors.Is(err, sql.ErrNoRows) {
				writeJSON(w, contractOperations{Revision: "0", Operations: []contractOperation{}})
				return
			}
			if err != nil {
				http.Error(w, "contract storage unavailable", http.StatusInternalServerError)
				return
			}
			index, err := indexContractOperations(ctx, contract)
			if err != nil {
				http.Error(w, "could not index OpenAPI operations", http.StatusUnprocessableEntity)
				return
			}
			writeJSON(w, index)
			return
		}
		editor := params.Get("view") == "editor"
		if (settings || editor) && (err == nil || errors.Is(err, sql.ErrNoRows)) {
			mode := contract.Mode
			if errors.Is(err, sql.ErrNoRows) {
				mode = "off"
			}
			reply := map[string]any{"enabled": err == nil, "validateResponses": contract.ValidateResponses, "mode": mode}
			if editor || contract.PublicDocumentation {
				reply["publicDocumentation"] = contract.PublicDocumentation
			}
			if editor || contract.PortalOIDC {
				reply["portalSecurity"] = portalSecurity(contract.PortalOIDC)
			}
			if editor || contract.GenerateDefaults {
				reply["generateDefaults"] = contract.GenerateDefaults
			}
			if editor || contract.GenerateDocument {
				reply["generateDocument"] = contract.GenerateDocument
			}
			if editor || contract.GenerateStubs {
				reply["generateStubs"] = contract.GenerateStubs
			}
			if editor {
				reply["document"] = contract.Document
				reply["revision"] = strconv.FormatInt(contract.Revision, 10)
				w.Header().Set("Cache-Control", "no-store")
			}
			writeJSON(w, reply)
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
		mode := params.Get("mode")
		if mode == "" {
			mode = "hard"
		}
		if mode != "none" && mode != "hard" && mode != "soft" && mode != "hard-spec" {
			http.Error(w, "unknown validation mode", 400)
			return
		}
		scope := params.Get("scope")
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
		var option, generateDocument, generateDefaults, publicDocumentation *bool
		for name, target := range map[string]**bool{"generateStubs": &option, "generateDocument": &generateDocument, "generateDefaults": &generateDefaults, "publicDocumentation": &publicDocumentation} {
			value, ok := params[name]
			if !ok {
				continue
			}
			if len(value) != 1 || (value[0] != "true" && value[0] != "false") {
				http.Error(w, name+" must be true or false", 400)
				return
			}
			enabled := value[0] == "true"
			*target = &enabled
		}
		var portalOIDC *bool
		if values, ok := params["portalSecurity"]; ok {
			if len(values) != 1 || values[0] != "NONE" && values[0] != "OIDC" {
				http.Error(w, "invalid portal security", 400)
				return
			}
			on := values[0] == "OIDC"
			portalOIDC = &on
		}
		generation := models.OpenAPIStubGeneration{Enabled: option, PortalOIDC: portalOIDC, GenerateDocument: generateDocument, GenerateDefaults: generateDefaults, PublicDocumentation: publicDocumentation}
		contract := models.OpenAPIContract{Document: document, ValidateResponses: scope == "requests-and-responses", Mode: mode}
		if !saveProjectContract(w, ctx, store, project, contract, revision, generation) {
			return
		}
	case http.MethodDelete:
		if !contractWriteOK(w, store.DeleteOpenAPIContract(ctx, project, revision)) {
			return
		}
	default:
		http.Error(w, "unsupported method", 405)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func saveProjectContract(w http.ResponseWriter, ctx context.Context, store contractStore, project int, contract models.OpenAPIContract, revision *int64, generation models.OpenAPIStubGeneration) bool {
	var buildErr error
	generation.PreviousGroups = previousOpenAPIGroups
	generation.Build = func(defaults bool) ([]models.RestStub, error) {
		var stubs []models.RestStub
		stubs, buildErr = compileOpenAPIWithDefaults([]byte(contract.Document), project, true, true, defaults)
		return stubs, buildErr
	}
	err := store.PutOpenAPIContract(ctx, project, contract, revision, generation)
	if buildErr != nil {
		writeOpenAPIGenerationError(w, buildErr)
		return false
	}
	if errors.Is(err, storage.ErrOpenAPIStubConflict) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		writeJSON(w, map[string]string{"code": "generated_stub_conflict", "message": err.Error()})
		return false
	}
	if errors.Is(err, models.ErrUnknownRateLimit) {
		http.Error(w, err.Error(), 400)
		return false
	}
	return contractWriteOK(w, err)
}

func contractWriteOK(w http.ResponseWriter, err error) bool {
	if errors.Is(err, storage.ErrConflict) {
		http.Error(w, "The saved contract changed. Reload the saved version before writing.", http.StatusConflict)
		return false
	}
	if err != nil {
		http.Error(w, "contract storage unavailable", 500)
		return false
	}
	return true
}

func (s *Rest) projectContract(ctx context.Context, project int) (*cachedContract, error) {
	if local, ok := s.stubProvider.(*playbackStore); ok && local.openAPI != nil {
		return &local.openAPI.contract, nil
	}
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
	if contract.Mode == "none" {
		// Retain only the revision so storage can omit the document on subsequent requests.
		if known != contract.Revision {
			slot.Store(&cachedContract{project: project, revision: contract.Revision})
		}
		return nil, nil
	}
	if known == contract.Revision && cached != nil {
		return cached, nil
	}
	router, err := compileContract(ctx, contract.Document, contract.ValidateResponses)
	if err != nil {
		return nil, err
	}
	cached = &cachedContract{project: project, revision: contract.Revision, router: router, validateResponses: contract.ValidateResponses, soft: contract.Mode == "soft"}
	if contract.Mode == "hard-spec" {
		cached.errorMedia = indexContractMedia(contract.Document)
	}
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

type contractCheck struct {
	warn       func(string)
	graph      graphValidation
	response   *openapi3filter.RequestValidationInput
	errorInput *openapi3filter.RequestValidationInput
	errorMedia contractMediaIndex
	soft       bool
	issues     models.ValidationIssues
}

// Keep the complete stream available to request matching and templates even when
// the prefix examined for validation reaches the limit.
func prepareContractBody(r, req *http.Request) error {
	const limit = 1 << 20
	body := r.Body
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(data), body), body}
	if err != nil {
		return err
	}
	if len(data) > limit {
		return &http.MaxBytesError{Limit: limit}
	}
	req.Body = io.NopCloser(bytes.NewReader(data))
	req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }
	media, _, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if len(data) > 0 && (media == "application/json" || strings.HasSuffix(media, "+json")) && !json.Valid(data) {
		return errors.New("request body is not a complete JSON value")
	}
	return nil
}

func (s *Rest) acceptContractRequest(w http.ResponseWriter, r *http.Request, project int, path, escapedPath string) (contractCheck, bool) {
	var check contractCheck
	contract, err := s.projectContract(r.Context(), project)
	if err != nil {
		http.Error(w, "could not load OpenAPI contract", 500)
		return check, false
	}
	if contract == nil {
		return check, true
	}
	check, status := contract.checkRequest(w, r, path, escapedPath)
	if status != 0 {
		s.logUnservedContractIssues(r, project, path, status, check.issues)
	}
	return check, status == 0
}

// A nonzero status means the validation error has already been written.
func (contract *cachedContract) checkRequest(w http.ResponseWriter, r *http.Request, path, escapedPath string) (contractCheck, int) {
	var check contractCheck
	check.warn = contract.warn
	check.soft = contract.soft
	check.errorMedia = contract.errorMedia
	req := r.Clone(r.Context())
	req.URL.Path, req.URL.RawPath = path, escapedPath
	route, params, err := contract.router.FindRoute(req)
	if err == nil {
		options := &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc, SkipSettingDefaults: true}
		options.WithCustomSchemaErrorFunc(func(e *openapi3.SchemaError) string { return e.Reason })
		input := &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route, Options: options}
		if check.errorMedia != nil {
			check.errorInput = input
			options.MultiError = true
		}
		if contract.validateResponses {
			check.response = input
		}
		if route.Operation.RequestBody != nil && r.Body != nil {
			err = prepareContractBody(r, req)
		}
		if err == nil {
			err = openapi3filter.ValidateRequest(r.Context(), input)
		}
	}
	if err == nil {
		return check, 0
	}
	check.addIssues("request", err)
	if check.soft {
		return check, 0
	}
	status := http.StatusBadRequest
	var size *http.MaxBytesError
	if check.errorMedia != nil {
		if errors.As(err, &size) {
			status = http.StatusRequestEntityTooLarge
		}
		status = check.writeError(w, status, err)
	} else if errors.As(err, &size) {
		status = contractReadError(w, err)
	} else {
		writeContractError(w, status, err)
	}
	return check, status
}

func writeContractError(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	var entries []map[string]any
	for _, failure := range contractFailures(err) {
		entries = append(entries, map[string]any{"code": 103, "title": "OpenAPI schema validation error", "detail": failure.Error()})
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"errors": entries})
}

func contractFailures(err error) []error {
	if multiple, ok := err.(openapi3.MultiError); ok {
		return multiple
	}
	return []error{err}
}

func (check *contractCheck) addIssues(direction string, err error) {
	if check.warn != nil {
		check.warn(direction)
	}
	for _, failure := range contractFailures(err) {
		check.issues = append(check.issues, contractIssue(direction, failure))
	}
}

func (s *Rest) logUnservedContractIssues(r *http.Request, project int, path string, status int, issues models.ValidationIssues) {
	if logger, ok := s.journalLogger(r); ok && len(issues) > 0 {
		_ = logger.RecordRestRequest(r.Context(), models.RestRequestLog{ProjectID: project, Method: r.Method, Path: path, Status: status, ValidationIssues: issues})
	}
}
