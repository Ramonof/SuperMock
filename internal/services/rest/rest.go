package rest

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/goroovy"
	storageerrors "SuperStub/internal/storage"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/gorilla/mux"
	"gopkg.in/yaml.v3"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type StubSaver interface {
	SaveStub(
		ctx context.Context,
		stub models.RestStub,
	) (models.RestStub, error)
}

type StubBatchSaver interface {
	SaveStubs(ctx context.Context, stubs []models.RestStub) error
}

type StubProvider interface {
	Stub(
		ctx context.Context,
		projectId string,
		stubId string,
	) (models.RestStub, error)
	Stubs(
		ctx context.Context,
		projectId string,
	) ([]models.RestStub, error)
}

type StubUpdater interface {
	UpdateStub(
		ctx context.Context,
		stub models.RestStub,
	) (models.RestStub, error)
}

type StubDeleter interface {
	DeleteStub(
		ctx context.Context,
		projectId string,
		stubId string,
	) (int64, error)
}

type Rest struct {
	log          *slog.Logger
	stubSaver    StubSaver
	stubProvider StubProvider
	stubUpdater  StubUpdater
	stubDeleter  StubDeleter
	contracts    contractCache
}

type requestLogger interface {
	RecordRestRequest(context.Context, models.RestRequestLog) error
}

type responseSequencer interface {
	NextRestResponse(context.Context, models.RestStub) (models.RestStub, error)
}

func New(log *slog.Logger, stubSaver StubSaver, stubProvider StubProvider, updater StubUpdater, deleter StubDeleter) *Rest {
	return &Rest{log: log, stubSaver: stubSaver, stubProvider: stubProvider, stubUpdater: updater, stubDeleter: deleter}
}

func (service *Rest) GetAllRestStubs(w http.ResponseWriter, r *http.Request) {
	var stubs []models.RestStub
	params := mux.Vars(r)
	projectId := params["project_id"]
	stubs, err := service.stubProvider.Stubs(context.TODO(), projectId)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if stubs == nil {
		stubs = []models.RestStub{}
	}
	json.NewEncoder(w).Encode(stubs)
}

func (service *Rest) GetRestStubById(w http.ResponseWriter, r *http.Request) {
	params := mux.Vars(r)
	id := params["id"]
	projectId := params["project_id"]
	stub, err := service.stubProvider.Stub(context.TODO(), projectId, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	json.NewEncoder(w).Encode(stub)
}

func (service *Rest) CreateRestStub(w http.ResponseWriter, r *http.Request) {
	var stub models.RestStub
	params := mux.Vars(r)
	projectId := params["project_id"]
	err := json.NewDecoder(r.Body).Decode(&stub)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	stub.ProjectId, err = strconv.Atoi(projectId)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if stub.Path != anyURL && !strings.HasPrefix(stub.Path, "/") {
		stub.Path = "/" + stub.Path
	}
	if err := validateRestStub(stub); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	stub, err = service.stubSaver.SaveStub(r.Context(), stub)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, stub)
}

func (service *Rest) UpdateRestStub(w http.ResponseWriter, r *http.Request) {
	params := mux.Vars(r)
	projectId := params["project_id"]
	stubId := params["id"]
	var stub models.RestStub
	err := json.NewDecoder(r.Body).Decode(&stub)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	stub.ProjectId, err = strconv.Atoi(projectId)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	stub.ID, err = strconv.Atoi(stubId)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if stub.Path != anyURL && !strings.HasPrefix(stub.Path, "/") {
		stub.Path = "/" + stub.Path
	}
	if err := validateRestStub(stub); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	saved, err := service.stubUpdater.UpdateStub(r.Context(), stub)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, saved)
}

func writeStorageError(w http.ResponseWriter, err error) {
	if errors.Is(err, storageerrors.ErrConflict) {
		http.Error(w, "a stub with this name or route already exists", http.StatusConflict)
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

func validateRestStub(stub models.RestStub) error {
	if binding := stub.CSVBinding(); binding != nil {
		if _, err := parseCSVFilter(binding); err != nil {
			return err
		}
	}
	if stub.URLCondition() != nil && stub.Path != anyURL {
		return errors.New("URL conditions require path *")
	}
	if stub.EffectivePriority() < 1 {
		return errors.New("priority must be a positive integer")
	}
	if strings.TrimSpace(stub.Name) == "" {
		return errors.New("name is required")
	}
	if stub.Path != anyURL && (stub.Path == "/" || !strings.HasPrefix(stub.Path, "/")) {
		return errors.New("path must be a non-root absolute path or * for any URL")
	}
	if !utf8.ValidString(stub.ResponseBody) {
		return errors.New("response body must be valid UTF-8")
	}
	if stub.ResponseStatus == 0 {
		stub.ResponseStatus = http.StatusOK
	}
	if stub.ResponseStatus < 100 || stub.ResponseStatus > 599 {
		return errors.New("response_status must be between 100 and 599")
	}
	if stub.Method == "" {
		return errors.New("method is required")
	}
	if stub.Method != "ANY" && stub.Method != http.MethodGet && stub.Method != http.MethodPost && stub.Method != http.MethodPut && stub.Method != http.MethodPatch && stub.Method != http.MethodDelete && stub.Method != http.MethodHead && stub.Method != http.MethodOptions {
		return errors.New("method must be a supported HTTP method or ANY")
	}
	if stub.Type == "json" && !json.Valid([]byte(stub.ResponseBody)) {
		return errors.New("JSON response body must contain valid JSON")
	}
	if stub.Type == "template" {
		if err := validateHeaderTemplates(stub.ResponseHeaders); err != nil {
			return err
		}
		if _, err := parseRequestTemplate(stub.ResponseBody); err != nil {
			return err
		}
	}
	if stub.Type != "template" && stub.Type != "json" && stub.Type != "goroovy" && stub.Type != "javascript" {
		if stub.Type != "text" && stub.Type != "base64" {
			return errors.New("type must be json, text, base64, template, goroovy, or javascript")
		}
	}
	if err := stub.ChunkedDelay.Validate(); err != nil {
		return err
	}
	if err := stub.DelayDistribution.Validate(); err != nil {
		return err
	}
	if stub.DelayDistribution != nil && stub.ResponseDelayMs != 0 {
		return errors.New("select either a fixed or a random response delay")
	}
	if stub.ResponseDelayMs < 0 || stub.ResponseDelayMs > models.MaxResponseDelayMS {
		return errors.New("response_delay_ms must be between 0 and 60000")
	}
	if stub.Type == "base64" {
		if _, err := base64.StdEncoding.DecodeString(stub.ResponseBody); err != nil {
			return errors.New("base64 response body is invalid")
		}
	}
	if stub.QueryParams != "" {
		var params map[string]string
		if err := json.Unmarshal([]byte(stub.QueryParams), &params); err != nil || params == nil {
			return errors.New("query_params must be a JSON object of string values")
		}
	}
	if stub.ResponseHeaders == "" {
		stub.ResponseHeaders = "{}"
	}
	var headers map[string]string
	if err := json.Unmarshal([]byte(stub.ResponseHeaders), &headers); err != nil || headers == nil {
		return errors.New("response_headers must be a JSON object of string values")
	}
	for name, value := range headers {
		if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "\r\n:") || strings.ContainsAny(value, "\r\n") {
			return errors.New("response_headers contains an invalid header")
		}
	}
	return validateResponseSteps(stub)
}

func (service *Rest) DeleteRestStub(w http.ResponseWriter, r *http.Request) {
	params := mux.Vars(r)
	id := params["id"]
	projectId := params["project_id"]

	deleted, err := service.stubDeleter.DeleteStub(context.TODO(), projectId, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if deleted == 0 {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

const anyURL = "*"

func matchesPath(pattern, actual string) bool {
	if pattern == anyURL {
		return true
	}
	patternParts, actualParts := strings.Split(strings.Trim(pattern, "/"), "/"), strings.Split(strings.Trim(actual, "/"), "/")
	if len(patternParts) != len(actualParts) {
		return false
	}
	for i, part := range patternParts {
		if len(part) >= 2 && part[0] == '{' && part[len(part)-1] == '}' {
			if actualParts[i] == "" {
				return false
			}
			continue
		}
		if part != actualParts[i] {
			return false
		}
	}
	return true
}

func pathSpecificity(pattern string) int {
	if pattern == anyURL {
		return -1
	}
	score := 0
	for _, segment := range strings.Split(strings.Trim(pattern, "/"), "/") {
		if !(len(segment) >= 2 && segment[0] == '{' && segment[len(segment)-1] == '}') {
			score++
		}
	}
	return score
}

func conditionSpecificity(stub models.RestStub) int {
	var query map[string]string
	_ = json.Unmarshal([]byte(stub.QueryParams), &query)
	return len(query) + stub.RequestConditions.Count()
}

func matchesQuery(config string, actual map[string][]string) bool {
	if config == "" || config == "{}" {
		return true
	}
	var expected map[string]string
	if json.Unmarshal([]byte(config), &expected) != nil {
		return false
	}
	for key, value := range expected {
		values := actual[key]
		if len(values) == 0 || values[0] != value {
			return false
		}
	}
	return true
}

func (service *Rest) ServeStub(w http.ResponseWriter, r *http.Request) {
	projectPath, ok := strings.CutPrefix(r.URL.Path, "/projects/")
	projectId, relativePath, _ := strings.Cut(projectPath, "/")
	projectNumber, parseErr := strconv.Atoi(projectId)
	if !ok || parseErr != nil || projectNumber < 1 {
		http.NotFound(w, r)
		return
	}
	var stubs []models.RestStub
	method := r.Method
	path := "/" + relativePath
	target := projectRequestTarget(r.URL, projectId)
	responseContract, accepted := service.acceptContractRequest(w, r, projectNumber, path, target.path)
	if !accepted {
		return
	}

	stubs, err := service.stubProvider.Stubs(context.TODO(), projectId)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	matching := make([]models.RestStub, 0)
	for _, stub := range stubs {
		if matchesStubURL(stub, path, target) && matchesQuery(stub.QueryParams, r.URL.Query()) && (stub.Method == "ANY" || stub.Method == method) && stub.RequestConditions.MatchesHeadersAndCookies(r) {
			matching = append(matching, stub)
		}
	}
	sort.SliceStable(matching, func(i, j int) bool {
		if a, b := matching[i].EffectivePriority(), matching[j].EffectivePriority(); a != b {
			return a < b
		}
		if a, b := stubPathSpecificity(matching[i]), stubPathSpecificity(matching[j]); a != b {
			return a > b
		}
		if (matching[i].Method == method) != (matching[j].Method == method) {
			return matching[i].Method == method
		}
		if a, b := conditionSpecificity(matching[i]), conditionSpecificity(matching[j]); a != b {
			return a > b
		}
		return matching[i].ID < matching[j].ID
	})
	matching, dataRows, err := service.filterCSVStubs(r, projectNumber, path, matching)
	if err != nil {
		http.Error(w, "failed to read CSV data source", http.StatusInternalServerError)
		return
	}
	stub, found, rejectedBodies, err := service.selectResponse(w, r, projectNumber, matching)
	if err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			http.Error(w, "request body exceeds 1 MiB", http.StatusRequestEntityTooLarge)
		case errors.Is(err, errReadingBody):
			http.Error(w, errReadingBody.Error(), http.StatusBadRequest)
		default:
			http.Error(w, "failed to select response scenario", http.StatusInternalServerError)
		}
		return
	}
	if found {
		if delay := stub.ResponseDelayMilliseconds(); delay > 0 {
			timer := time.NewTimer(time.Duration(delay) * time.Millisecond)
			select {
			case <-r.Context().Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		response := &responseStatusWriter{ResponseWriter: w, contract: responseContract}
		if stub.Type == "template" {
			service.serveRequestTemplate(response, r, stub, path, dataRows[stub.ID])
		} else if stub.Type == "json" {
			service.handleJsonResponse(response, r, stub)
		} else if stub.Type == "text" || stub.Type == "base64" {
			body := []byte(stub.ResponseBody)
			contentType := "text/plain; charset=utf-8"
			if stub.Type == "base64" {
				body, _ = base64.StdEncoding.DecodeString(stub.ResponseBody)
				contentType = "application/octet-stream"
			}
			service.writeStubResponse(response, r, stub, body, contentType)
		} else {
			service.handleGoroovyResponse(response, r, stub)
		}
		if logger, ok := service.stubProvider.(requestLogger); ok {
			_ = logger.RecordRestRequest(r.Context(), models.RestRequestLog{ProjectID: projectNumber, StubID: &stub.ID, Method: method, Path: path, Status: response.finalStatus(), Matched: true})
		}
		return
	}

	if logger, ok := service.stubProvider.(requestLogger); ok {
		misses := nearestStubs(r, path, target, stubs, rejectedBodies, dataRows)
		_ = logger.RecordRestRequest(r.Context(), models.RestRequestLog{ProjectID: projectNumber, Method: method, Path: path, Status: http.StatusNotFound, Matched: false, NearMisses: misses})
	}
	http.Error(w, "No such stub", http.StatusNotFound)
}

func (service *Rest) ExportOpenAPI(w http.ResponseWriter, r *http.Request) {
	projectID := mux.Vars(r)["project_id"]
	stubs, err := service.stubProvider.Stubs(r.Context(), projectID)
	if err != nil {
		http.Error(w, "failed to load stubs", http.StatusInternalServerError)
		return
	}
	doc := map[string]interface{}{"openapi": "3.0.3", "info": map[string]string{"title": "SuperMock project " + projectID, "version": "1.0.0"}, "paths": map[string]interface{}{}}
	paths := doc["paths"].(map[string]interface{})
	sort.SliceStable(stubs, func(i, j int) bool {
		if a, b := conditionSpecificity(stubs[i]), conditionSpecificity(stubs[j]); a != b {
			return a < b
		}
		return stubs[i].ID < stubs[j].ID
	})
	for _, stub := range stubs {
		pathKey := stub.Path
		if pathKey == anyURL {
			pathKey = "x-supermock-any-url"
		}
		pathItem, _ := paths[pathKey].(map[string]interface{})
		if pathItem == nil {
			pathItem = map[string]interface{}{}
			paths[pathKey] = pathItem
		}
		method := strings.ToLower(stub.Method)
		if method == "any" {
			method = "x-supermock-any"
		}
		if operation, ok := pathItem[method].(map[string]interface{}); ok {
			operation["x-supermock-variants"] = append(operation["x-supermock-variants"].([]openAPIVariant), variantFromStub(stub))
			continue
		}
		var body interface{}
		if json.Unmarshal([]byte(stub.ResponseBody), &body) != nil {
			body = stub.ResponseBody
		}
		var headers map[string]string
		_ = json.Unmarshal([]byte(stub.ResponseHeaders), &headers)
		responseHeaders := map[string]interface{}{}
		for name, value := range headers {
			responseHeaders[name] = map[string]interface{}{"schema": map[string]string{"type": "string"}, "example": value}
		}
		status := stub.ResponseStatus
		if status == 0 {
			status = 200
		}
		contentType := "application/json"
		if headers["Content-Type"] != "" {
			contentType = headers["Content-Type"]
		} else if stub.Type == "text" {
			contentType = "text/plain"
		} else if stub.Type == "base64" {
			contentType = "application/octet-stream"
		}
		pathItem[method] = map[string]interface{}{"x-supermock-variants": []openAPIVariant{variantFromStub(stub)}, "operationId": stub.Name, "responses": map[string]interface{}{strconv.Itoa(status): map[string]interface{}{"description": "Mock response", "headers": responseHeaders, "content": map[string]interface{}{contentType: map[string]interface{}{"example": body}}}}}
	}
	w.Header().Set("Content-Type", "application/vnd.oai.openapi+json")
	_ = json.NewEncoder(w).Encode(doc)
}

func (service *Rest) ImportOpenAPI(w http.ResponseWriter, r *http.Request) {
	projectID, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil {
		http.Error(w, "invalid project id", http.StatusBadRequest)
		return
	}
	specBytes, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 5<<20))
	if err != nil {
		http.Error(w, "OpenAPI document is too large or unreadable", http.StatusBadRequest)
		return
	}
	if !json.Valid(specBytes) {
		var yamlValue interface{}
		if err := yaml.Unmarshal(specBytes, &yamlValue); err != nil {
			http.Error(w, "invalid OpenAPI JSON or YAML", http.StatusBadRequest)
			return
		}
		specBytes, err = json.Marshal(yamlValue)
		if err != nil {
			http.Error(w, "invalid OpenAPI YAML", http.StatusBadRequest)
			return
		}
	}
	var doc struct {
		Components importComponents `json:"components"`
		OpenAPI string                                `json:"openapi"`
		Paths   map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(specBytes, &doc); err != nil {
		http.Error(w, "invalid OpenAPI JSON", http.StatusBadRequest)
		return
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.") || doc.Paths == nil {
		http.Error(w, "an OpenAPI 3 document with paths is required", http.StatusBadRequest)
		return
	}
	paths := make([]string, 0, len(doc.Paths))
	for path := range doc.Paths {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	stubs := make([]models.RestStub, 0)
	exampleBytes := 0
	seenNames, seenRoutes := map[string]bool{}, map[string]bool{}
	for _, path := range paths {
		operations := doc.Paths[path]
		if path == "x-supermock-any-url" {
			path = anyURL
		} else if path == anyURL {
			http.Error(w, "use x-supermock-any-url for an any-URL route", http.StatusBadRequest)
			return
		}
		methods := make([]string, 0, len(operations))
		for method := range operations {
			methods = append(methods, method)
		}
		sort.Strings(methods)
		for _, method := range methods {
			rawOperation := operations[method]
			method = strings.ToUpper(method)
			if method == "X-SUPERMOCK-ANY" {
				method = "ANY"
			} else if !map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true, "HEAD": true, "OPTIONS": true}[method] {
				continue
			}
			var operation struct {
				Variants    []openAPIVariant `json:"x-supermock-variants"`
				OperationID string           `json:"operationId"`
				Responses   map[string]json.RawMessage `json:"responses"`
			}
			if err := json.Unmarshal(rawOperation, &operation); err != nil {
				http.Error(w, "invalid operation in OpenAPI document", http.StatusBadRequest)
				return
			}
			if operation.Variants != nil || method == "ANY" {
				if len(operation.Variants) == 0 {
					http.Error(w, "expected nonempty x-supermock-variants", 400)
					return
				}
				for _, v := range operation.Variants {
					stub := v.stub(projectID, path, method)
					if err := validateRestStub(stub); err != nil {
						http.Error(w, "invalid mock variant: "+err.Error(), 400)
						return
					}
					route := importRouteKey(stub)
					if seenNames[stub.Name] || seenRoutes[route] {
						http.Error(w, "duplicate variant name or route", 400)
						return
					}
					seenNames[stub.Name], seenRoutes[route] = true, true
					stubs = append(stubs, stub)
				}
				continue
			}
			status, response, responseType, contentType := 200, "{}", "json", "application/json"
			codes := make([]int, 0, len(operation.Responses))
			for code := range operation.Responses {
				if n, e := strconv.Atoi(code); e == nil && n >= 100 && n <= 599 {
					codes = append(codes, n)
				}
			}
			sort.Ints(codes)
			if len(codes) > 0 {
				status = codes[0]
				var example json.RawMessage
				contentType, example, err = doc.Components.responseExample(operation.Responses[strconv.Itoa(status)])
				if err != nil {
					http.Error(w, method+" "+path+": "+err.Error(), 400)
					return
				}
				exampleBytes += len(example)
				if exampleBytes > 32<<20 {
					http.Error(w, "expanded OpenAPI examples exceed 32 MiB", 413)
					return
				}
				if len(example) > 0 {
					if contentType == "application/json" || strings.HasSuffix(contentType, "+json") {
						response = string(example)
					} else {
						responseType = "text"
						if contentType == "application/octet-stream" {
							responseType = "base64"
						}
						if example[0] != '"' || json.Unmarshal(example, &response) != nil {
							http.Error(w, "expected a string example for "+contentType, 400)
							return
						}
					}
				}
			}
			name := operation.OperationID
			if name == "" {
				name = method + " " + path
			}
			name = strings.ReplaceAll(name, " ", "_")
			routeKey := importRouteKey(models.RestStub{Path: path, Method: method, QueryParams: "{}"})
			if seenNames[name] || seenRoutes[routeKey] {
				http.Error(w, "OpenAPI document contains duplicate operation names or routes", http.StatusBadRequest)
				return
			}
			seenNames[name], seenRoutes[routeKey] = true, true
			headersJSON, _ := json.Marshal(map[string]string{"Content-Type": contentType})
			stub := models.RestStub{Name: name, ProjectId: projectID, Path: path, Method: method, Type: responseType, ResponseBody: response, ResponseStatus: status, ResponseHeaders: string(headersJSON), ResponseSequence: "[]", QueryParams: "{}"}
			if err := validateRestStub(stub); err != nil {
				http.Error(w, "invalid operation: "+err.Error(), http.StatusBadRequest)
				return
			}
			stubs = append(stubs, stub)
		}
	}
	batchSaver, ok := service.stubSaver.(StubBatchSaver)
	if !ok {
		http.Error(w, "atomic OpenAPI import is unavailable", http.StatusInternalServerError)
		return
	}
	if err := batchSaver.SaveStubs(r.Context(), stubs); err != nil {
		if errors.Is(err, storageerrors.ErrConflict) {
			http.Error(w, "an imported stub conflicts with an existing name or route", http.StatusConflict)
		} else {
			http.Error(w, "failed to save imported operations", http.StatusInternalServerError)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"imported": len(stubs)})
}

func (service *Rest) handleJsonResponse(w http.ResponseWriter, r *http.Request, stub models.RestStub) {
	var value interface{}
	if err := json.Unmarshal([]byte(stub.ResponseBody), &value); err != nil {
		http.Error(w, "Invalid JSON response configured for stub", http.StatusInternalServerError)
		return
	}
	service.writeStubResponse(w, r, stub, []byte(stub.ResponseBody), "application/json")
}

func (service *Rest) writeStubResponse(w http.ResponseWriter, r *http.Request, stub models.RestStub, body []byte, defaultContentType string) {
	var headers map[string]string
	if stub.ResponseHeaders != "" {
		if err := json.Unmarshal([]byte(stub.ResponseHeaders), &headers); err != nil {
			http.Error(w, "Invalid response headers configured for stub", http.StatusInternalServerError)
			return
		}
	}
	targetHeaders := w.Header()
	tracked, _ := w.(*responseStatusWriter)
	validate := tracked != nil && tracked.contract != nil
	if validate {
		targetHeaders = targetHeaders.Clone()
	}
	for name, value := range headers {
		targetHeaders.Set(name, value)
	}
	if targetHeaders.Get("Content-Type") == "" && defaultContentType != "" {
		targetHeaders.Set("Content-Type", defaultContentType)
	}
	status := stub.ResponseStatus
	if status == 0 {
		status = http.StatusOK
	}
	if stub.ChunkedDelay != nil && r.Method == http.MethodHead && status >= 200 && status != 204 && status != 304 && targetHeaders.Get("Content-Length") == "" {
		targetHeaders.Set("Content-Length", strconv.Itoa(len(body)))
	}
	if validate {
		if err := validateRenderedResponse(r.Context(), tracked.contract, status, targetHeaders, body); err != nil {
			writeContractError(w, http.StatusInternalServerError, err)
			return
		}
		for name, values := range targetHeaders {
			w.Header()[name] = values
		}
	}
	w.WriteHeader(status)
	if stub.ChunkedDelay != nil {
		if r.Method != http.MethodHead && status >= 200 && status != 204 && status != 304 {
			writePacedBody(r.Context(), w, body, *stub.ChunkedDelay)
		}
		return
	}
	_, _ = w.Write(body)
}

func (service *Rest) handleGoroovyResponse(w http.ResponseWriter, r *http.Request, stub models.RestStub) {
	tokens := make([]*goroovy.Tokenized, 0)
	newLexer := goroovy.NewLexer(strings.NewReader(stub.ResponseBody))
	for {
		pos, tok, lit := newLexer.Lex()
		if tok == goroovy.EOF {
			break
		}

		tokens = append(tokens, &goroovy.Tokenized{Line: pos.Line, Col: pos.Column, Token: tok, Lit: lit})
	}

	newParser := goroovy.NewParser(tokens)
	newParser.AddVariable("res1", "{\"test\":\"body\"}")
	data, err := io.ReadAll(r.Body)
	if err == nil {
		var jsonMap map[string]interface{}
		json.Unmarshal(data, &jsonMap)
		id, ok := jsonMap["id"]
		if ok {
			newParser.AddVariable("request.body.id", id.(string))
		} else {
			newParser.AddVariable("request.body.id", "a")
		}
	}
	res, err := newParser.ParseTokens()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
	service.writeStubResponse(w, r, stub, []byte(res), "application/json")
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(value)
}
