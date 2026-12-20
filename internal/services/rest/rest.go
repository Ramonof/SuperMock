package rest

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/goroovy"
	storageerrors "SuperStub/internal/storage"
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gorilla/mux"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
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
	proxyOrigins projectProxyOrigins
	webhooks     webhookDispatcher
	recording    recordingConfig
	log          *slog.Logger
	stubSaver    StubSaver
	stubProvider StubProvider
	stubUpdater  StubUpdater
	stubDeleter  StubDeleter
	contracts    contractCache
	graphSchemas graphSchemaCache
	mockIssuers  map[string]*mockIssuer
}

type requestLogger interface {
	RecordRestRequest(context.Context, models.RestRequestLog) error
}

type responseSequencer interface {
	NextRestResponse(context.Context, models.RestStub) (models.RestStub, error)
}

func New(log *slog.Logger, stubSaver StubSaver, stubProvider StubProvider, updater StubUpdater, deleter StubDeleter) *Rest {
	return &Rest{proxyOrigins: loadProjectProxyOrigins(log), mockIssuers: loadMockIssuers(), log: log, stubSaver: stubSaver, stubProvider: stubProvider, stubUpdater: updater, stubDeleter: deleter, recording: loadRecordingConfig(log), webhooks: newWebhookDispatcher(log, stubProvider)}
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
	if err := service.validateStoredStub(stub); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	stub, err = service.writeContractStub(r.Context(), stub, false)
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
	if err := service.validateStoredStub(stub); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	saved, err := service.writeContractStub(r.Context(), stub, true)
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
	if errors.Is(err, errPrototype) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if errors.Is(err, models.ErrUnknownRateLimit) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if errors.Is(err, storageerrors.ErrConflict) {
		http.Error(w, "a stub with this name or route already exists", http.StatusConflict)
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

func validateRestStub(stub models.RestStub) error {
	if c := stub.RequestConditions; c != nil && c.Expression != nil {
		if err := validateMatchExpression(*c.Expression); err != nil {
			return err
		}
	}
	if err := validateStateMatchers(stub.StateMatchers()); err != nil {
		return err
	}
	variables, err := validateStateOperations(stub.StateOperations())
	if err != nil {
		return err
	}
	if err := validateWebhooks(stub.Webhooks(), variables); err != nil {
		return err
	}
	if stub.RateLimitName != nil && !models.ValidRateLimitName(*stub.RateLimitName) {
		return errors.New("invalid rate_limit_name")
	}
	if binding := stub.CSVBinding(); binding != nil {
		if _, err := parseCSVFilter(binding); err != nil {
			return err
		}
	}
	if rule := stub.URLCondition(); rule != nil {
		if rule.PathTemplate != nil {
			if rule.PathTemplate.Template != stub.Path {
				return errors.New("stub path and URL template must match")
			}
		} else if stub.Path != anyURL {
			return errors.New("URL conditions require path *")
		}
	}
	if stub.EffectivePriority() < 1 {
		return errors.New("priority must be a positive integer")
	}
	if strings.TrimSpace(stub.Name) == "" {
		return errors.New("name is required")
	}
	rootTemplate := stub.Path == "/" && stub.URLCondition() != nil && stub.URLCondition().PathTemplate != nil
	if stub.Path != anyURL && !rootTemplate && (stub.Path == "/" || !strings.HasPrefix(stub.Path, "/")) {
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
	if stub.Method != "ANY" && !mockRequestMethod(stub.Method) {
		return errors.New("method must be a supported HTTP method or ANY")
	}
	if stub.Type == "json" && !json.Valid([]byte(stub.ResponseBody)) {
		return errors.New("JSON response body must contain valid JSON")
	}
	if stub.Type == "template" {
		if err := validateHeaderTemplates(stub.ResponseHeaders, variables); err != nil {
			return err
		}
		if _, err := compileTemplate(stub.ResponseBody, false, variables); err != nil {
			return err
		}
	}
	if stub.Type == fileTemplateType {
		if err := validateStoredFile(stub, variables); err != nil {
			return err
		}
	} else if stub.Type == identityType {
		if err := validateIdentity(stub); err != nil {
			return err
		}
	} else if stub.Type == "mountebank" {
		if _, _, err := parseMBCopy(stub.ResponseBody); err != nil {
			return err
		}
	} else if stub.Type == "proxy" {
		if err := validateProxyResponse(stub, variables); err != nil {
			return err
		}
	} else if stub.Type != "template" && stub.Type != "json" && stub.Type != "goroovy" && stub.Type != "javascript" {
		if stub.Type != "text" && stub.Type != "base64" {
			return errors.New("type must be json, text, base64, template, proxy, goroovy, or javascript")
		}
	}
	if err := stub.Fault.Validate(); err != nil {
		return err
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
		if stub.RequestConditions != nil {
			for name := range stub.RequestConditions.QueryParameters {
				if _, duplicate := params[name]; duplicate {
					return fmt.Errorf("query parameter %q is configured twice", name)
				}
			}
		}
	}
	if stub.ResponseHeaders == "" {
		stub.ResponseHeaders = "{}"
	}
	var headers responseHeaders
	if err := json.Unmarshal([]byte(stub.ResponseHeaders), &headers); err != nil {
		return fmt.Errorf("response_headers: %w", err)
	}
	return validateResponseSteps(stub)
}

func (service *Rest) DeleteRestStub(w http.ResponseWriter, r *http.Request) {
	params := mux.Vars(r)
	id := params["id"]
	projectId := params["project_id"]

	deleted, err := service.stubDeleter.DeleteStub(r.Context(), projectId, id)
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
		if !slices.Contains(values, value) {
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
	incoming := r
	r = service.authorizeMock(w, r, projectNumber)
	if r == nil {
		return
	}
	r = withRequestIdentity(r)
	// Preserve replayable bodies installed by request matching and validation.
	defer func() { incoming.Body = r.Body }()
	target := projectRequestTarget(r.URL, projectId)
	r = service.captureJournalData(r, projectNumber, target)
	if service.serveRecording(w, r, projectNumber, target) {
		return
	}
	var stubs []models.RestStub
	method := r.Method
	path := "/" + relativePath
	if service.applyChaos(w, r, projectNumber, path) {
		return
	}
	validation, accepted := service.acceptContractRequest(w, r, projectNumber, path, target.path)
	if !accepted {
		return
	}

	stubs, err := service.stubProvider.Stubs(context.TODO(), projectId)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		service.logUnservedContractIssues(r, projectNumber, path, http.StatusInternalServerError, validation.issues)
		return
	}

	matching := make([]models.RestStub, 0)
	for _, stub := range stubs {
		if matchesStubURL(stub, path, target) && matchesQuery(stub.QueryParams, r.URL.Query()) && (stub.Method == "ANY" || stub.Method == method) && stub.RequestConditions.MatchesRequestFields(r) {
			matching = append(matching, stub)
		}
	}
	explicitGraph := graphRoute(path, matching)
	var graph *graphSchemaEntry
	if explicitGraph {
		graph, accepted = service.acceptGraphQL(w, r, projectNumber, path, false, &validation)
		if !accepted {
			return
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
	var guards stateGuards
	matching, dataRows, stateMisses, err := service.filterDataStubs(w, r, projectNumber, path, target.path, matching, &guards)
	if err != nil {
		status := http.StatusInternalServerError
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		http.Error(w, "failed to evaluate request data", status)
		service.logUnservedContractIssues(r, projectNumber, path, status, validation.issues)
		return
	}
	var projectDelay *models.DelayDistribution
	loadDelay := func() bool {
		if store, ok := service.stubProvider.(projectDelayStore); ok {
			d, err := store.ProjectDelay(r.Context(), projectNumber)
			if err != nil {
				http.Error(w, "cannot read project response delay", http.StatusInternalServerError)
				return false
			}
			projectDelay = &d
		}
		return true
	}
	// Read settings before advancing a sequence or scenario.
	if len(matching) > 0 && !loadDelay() {
		return
	}
	stub, found, rejectedBodies, err := service.selectResponse(w, r, projectNumber, path, target.path, matching, &guards)
	r = withJournalStubMetadata(r, stub)
	if err != nil {
		var tooLarge *http.MaxBytesError
		var limited *models.RateLimitExceeded
		switch {
		case errors.As(err, &limited):
			service.serveRateLimited(w, r, projectNumber, path, stub.ID, limited.RetryAfter, validation.issues)
		case errors.As(err, &tooLarge):
			http.Error(w, "request body exceeds 1 MiB", http.StatusRequestEntityTooLarge)
			service.logUnservedContractIssues(r, projectNumber, path, http.StatusRequestEntityTooLarge, validation.issues)
		case errors.Is(err, errReadingBody):
			http.Error(w, errReadingBody.Error(), http.StatusBadRequest)
			service.logUnservedContractIssues(r, projectNumber, path, http.StatusBadRequest, validation.issues)
		default:
			http.Error(w, "failed to select response scenario", http.StatusInternalServerError)
			service.logUnservedContractIssues(r, projectNumber, path, http.StatusInternalServerError, validation.issues)
		}
		return
	}
	// A REST stub on a custom path takes precedence, including when
	// the project rejects invalid GraphQL requests.
	if !found && !explicitGraph {
		graph, accepted = service.acceptGraphQL(w, r, projectNumber, path, true, &validation)
		if !accepted {
			return
		}
	}
	if graph != nil && len(matching) == 0 && !loadDelay() {
		return
	}
	if found || graph != nil {
		if !waitForResponseDelay(r.Context(), stub.EffectiveDelayMilliseconds(projectDelay)) {
			return
		}
	}
	if found {
		response := &responseStatusWriter{ResponseWriter: w, validation: validation}
		abortStream := false
		var callbacks webhookBatch
		proxy, err := service.resolveProxy(projectNumber, stub)
		if err != nil {
			http.Error(response, "proxy target unavailable for this project", http.StatusForbidden)
		} else if err := service.prepareStubResponse(response, r, projectNumber, &stub, path, target.path, dataRows[stub.ID], &callbacks, proxy, guards[stub.ID]); err != nil {
			callbacks = webhookBatch{}
			writeTemplateError(response, err)
		} else if proxy != nil {
			service.serveProxy(response, r, projectNumber, stub, target, proxy)
		} else if stub.Fault != "" {
			abortStream = sendResponseFault(response, stub.Fault)
		} else if stub.Type == identityType {
			service.serveIdentity(response, r, projectNumber, stub)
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
		if logger, ok := service.journalLogger(r); ok {
			logger = callbacks.journal(logger)
			_ = logger.RecordRestRequest(r.Context(), models.RestRequestLog{ProjectID: projectNumber, StubID: &stub.ID, Method: method, Path: path, Status: response.finalStatus(), Matched: true, GraphQLCapture: response.validation.graph.capture, ValidationIssues: response.validation.issues})
		}
		service.webhooks.dispatch(callbacks, projectNumber, stub.ID)
		if abortStream {
			panic(http.ErrAbortHandler)
		}
		return
	}

	if graph != nil {
		service.serveGraphQLDefault(w, r, projectNumber, path, validation, graph)
		return
	}
	if logger, ok := service.journalLogger(r); ok {
		misses := nearestStubs(r, path, target, stubs, rejectedBodies, dataRows, stateMisses)
		_ = logger.RecordRestRequest(r.Context(), models.RestRequestLog{ProjectID: projectNumber, Method: method, Path: path, Status: http.StatusNotFound, Matched: false, NearMisses: misses, ValidationIssues: validation.issues})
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
		if method == "any" || method == "query" {
			method = "x-supermock-" + method
		}
		if operation, ok := pathItem[method].(map[string]interface{}); ok {
			operation["x-supermock-variants"] = append(operation["x-supermock-variants"].([]openAPIVariant), variantFromStub(stub))
			continue
		}
		if stub.Type == "proxy" || stub.Type == "mountebank" {
			description := "Proxied response"
			if stub.Type == "mountebank" {
				description = "Response with values copied from the request"
			}
			pathItem[method] = map[string]interface{}{"x-supermock-variants": []openAPIVariant{variantFromStub(stub)}, "operationId": stub.Name, "responses": map[string]interface{}{"default": map[string]string{"description": description}}}
			continue
		}
		var headers responseHeaders
		_ = json.Unmarshal([]byte(stub.ResponseHeaders), &headers)
		responseHeaders := headers.openAPI()
		status := stub.ResponseStatus
		if status == 0 {
			status = 200
		}
		contentType := "application/json"
		if media := headers.first("Content-Type"); media != "" {
			contentType = media
		} else if stub.Type == "text" {
			contentType = "text/plain"
		} else if stub.Type == "base64" {
			contentType = "application/octet-stream"
		}
		response := map[string]interface{}{"description": "Mock response", "headers": responseHeaders}
		if stub.Type == fileTemplateType {
			response["description"] = "Response selected from a set of files"
		} else {
			var body interface{}
			if json.Unmarshal([]byte(stub.ResponseBody), &body) != nil {
				body = stub.ResponseBody
			}
			response["content"] = map[string]interface{}{contentType: map[string]interface{}{"example": body}}
		}
		pathItem[method] = map[string]interface{}{"x-supermock-variants": []openAPIVariant{variantFromStub(stub)}, "operationId": stub.Name, "responses": map[string]interface{}{strconv.Itoa(status): response}}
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
	generate := false
	if values, supplied := r.URL.Query()["generateParameters"]; supplied {
		if len(values) != 1 || (values[0] != "false" && values[0] != "true") {
			http.Error(w, "generateParameters must be true or false", http.StatusBadRequest)
			return
		}
		generate = values[0] == "true"
	}
	stubs, err := openAPIStubs(specBytes, projectID, generate)
	if err != nil {
		writeOpenAPIGenerationError(w, err)
		return
	}
	if !service.checkProxyPermissions(w, projectID, stubs) {
		return
	}
	batchSaver, ok := service.stubSaver.(StubBatchSaver)
	if !ok {
		http.Error(w, "atomic OpenAPI import is unavailable", http.StatusInternalServerError)
		return
	}
	if err := batchSaver.SaveStubs(r.Context(), stubs); err != nil {
		if errors.Is(err, models.ErrUnknownRateLimit) {
			http.Error(w, err.Error(), 400)
			return
		}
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
	body := []byte(stub.ResponseBody)
	if !json.Valid(body) {
		http.Error(w, "Invalid JSON response configured for stub", http.StatusInternalServerError)
		return
	}
	service.writeStubResponse(w, r, stub, body, "application/json")
}

func (service *Rest) writeStubResponse(w http.ResponseWriter, r *http.Request, stub models.RestStub, body []byte, defaultContentType string) {
	service.writeHTTPResponse(w, r, stub, body, defaultContentType, nil)
}

func (service *Rest) writeHTTPResponse(w http.ResponseWriter, r *http.Request, stub models.RestStub, body []byte, defaultContentType string, upstream http.Header) {
	var headers responseHeaders
	if stub.ResponseHeaders != "" {
		if err := json.Unmarshal([]byte(stub.ResponseHeaders), &headers); err != nil {
			http.Error(w, "Invalid response headers configured for stub", http.StatusInternalServerError)
			return
		}
	}
	targetHeaders := w.Header()
	tracked, _ := w.(*responseStatusWriter)
	validate := tracked != nil && tracked.validation.response != nil
	if tracked != nil && tracked.validation.graph.mode != "" {
		check := &tracked.validation
		if err := check.graph.op.ValidateResponse(r.Context(), body); err != nil {
			check.addGraphIssue("response", err)
			if check.graph.mode == "hard" {
				graphFailure(w, 500, err)
				return
			}
		}
	}
	if validate {
		targetHeaders = targetHeaders.Clone()
	}
	for name, values := range upstream {
		targetHeaders[name] = values
	}
	for name, values := range headers {
		targetHeaders[http.CanonicalHeaderKey(name)] = values
	}
	if stub.RequestConditions != nil && stub.RequestConditions.MountebankCORS {
		applyMountebankCORS(targetHeaders, r)
	}
	if stub.OpenAPISourceKey != nil && stub.Type == "text" && len(body) == 0 {
		defaultContentType = ""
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
		if err := validateRenderedResponse(r.Context(), tracked.validation.response, status, targetHeaders, body); err != nil {
			tracked.validation.addIssues("response", err)
			if !tracked.validation.soft {
				tracked.validation.writeError(w, http.StatusInternalServerError, err)
				return
			}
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
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "request body exceeds 1 MiB limit", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "failed to read request body", http.StatusBadRequest)
		}
		return
	}
	id := "a"
	if len(data) > 0 {
		var request map[string]any
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if dec.Decode(&request) != nil || request == nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "request body must be a single JSON object", http.StatusBadRequest)
			return
		}
		if raw, ok := request["id"]; ok {
			switch value := raw.(type) {
			case string:
				id = value
			case json.Number:
				id = value.String()
			default:
				http.Error(w, "request id must be a string or number", http.StatusBadRequest)
				return
			}
		}
	}
	newParser.AddVariable("request.body.id", id)
	res, err := newParser.ParseTokens()
	if err != nil {
		http.Error(w, "failed to render configured response", http.StatusInternalServerError)
		return
	}
	service.writeStubResponse(w, r, stub, []byte(res), "application/json")
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(value)
}
