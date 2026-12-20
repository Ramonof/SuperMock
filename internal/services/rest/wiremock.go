package rest

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type wireURL string

func (u *wireURL) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil || value == "" {
		return errors.New("URL matcher must be a nonempty string")
	}
	*u = wireURL(value)
	return nil
}

type wireRequest struct {
	ClientIP             json.RawMessage                 `json:"clientIp,omitempty"`
	CustomMatcher        json.RawMessage                 `json:"customMatcher,omitempty"`
	BasicAuthCredentials json.RawMessage                 `json:"basicAuthCredentials,omitempty"`
	BodyPatterns         []models.BodyMatcher            `json:"bodyPatterns,omitempty"`
	Headers              map[string]models.StringMatcher `json:"headers,omitempty"`
	Cookies              map[string]models.StringMatcher `json:"cookies,omitempty"`
	Method               string                          `json:"method"`
	URL                  wireURL                         `json:"url,omitempty"`
	Path                 wireURL                         `json:"urlPath,omitempty"`
	Template             wireURL                         `json:"urlPathTemplate,omitempty"`
	Pattern              wireURL                         `json:"urlPattern,omitempty"`
	PathParameters       map[string]models.StringMatcher `json:"pathParameters,omitempty"`
	PathPattern          wireURL                         `json:"urlPathPattern,omitempty"`
	Query                map[string]models.StringMatcher `json:"queryParameters,omitempty"`
	FormParameters       map[string]models.StringMatcher `json:"formParameters,omitempty"`
	MultipartPatterns    []models.MultipartPattern       `json:"multipartPatterns,omitempty"`
}

func (req wireRequest) route() (string, *models.URLCondition, error) {
	count := 0
	for _, field := range []wireURL{req.URL, req.Path, req.Template, req.Pattern, req.PathPattern} {
		if field != "" {
			count++
		}
	}
	if count > 1 {
		return "", nil, errors.New("expected only one URL matcher")
	}
	if req.PathParameters != nil && req.Template == "" {
		return "", nil, errors.New("pathParameters require urlPathTemplate")
	}
	path := anyURL
	var rule *models.URLCondition
	var err error
	switch {
	case req.URL != "":
		rule, err = models.NewExactURL(string(req.URL))
	case req.PathPattern != "":
		rule, err = models.NewURLPattern(string(req.PathPattern), true)
	case req.Pattern != "" && req.Pattern != ".*":
		rule, err = models.NewURLPattern(string(req.Pattern), false)
	case req.Path == "/":
		// The native path field excludes root. Match the path alone so
		// query strings remain independent of an exact urlPath matcher.
		rule, err = models.NewURLPattern("/", true)
		return anyURL, rule, err
	case req.Path != "":
		path = string(req.Path)
	case req.Template != "":
		path = string(req.Template)
		rule, err = models.NewPathTemplateURL(path, req.PathParameters)
	}
	if (req.Path != "" || req.Template != "") && !strings.HasPrefix(path, "/") {
		return "", nil, errors.New("expected an absolute path")
	}
	return path, rule, err
}

type wireDataExists struct {
	Name       string          `json:"name"`
	Parameters wireSourceQuery `json:"parameters"`
}

type wireDataQuery string

func (q *wireDataQuery) UnmarshalJSON(raw []byte) error {
	var value *string
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return errors.New("expected a query string")
	}
	*q = wireDataQuery(*value)
	return nil
}

type wireSourceQuery struct {
	MatcherEnabled json.RawMessage `json:"matcherEnabled,omitempty"`
	ID             string          `json:"id"`
	Query          wireDataQuery   `json:"query"`
}

func wireDataID(binding *models.CSVBinding) string {
	id := binding.Name
	if binding.Kind == "database" {
		id = "database:" + id
	}
	if binding.SourceProjectID != 0 {
		id = "project:" + strconv.Itoa(binding.SourceProjectID) + ":" + id
	}
	return id
}

func decodeWireDataExists(raw json.RawMessage, binding *models.CSVBinding) (*models.CSVBinding, error) {
	var matcher wireDataExists
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if !uniqueJSONValue(json.NewDecoder(bytes.NewReader(raw)), 0, false) || decoder.Decode(&matcher) != nil || matcher.Name != "data-exists" {
		return nil, errors.New("expected a data-exists customMatcher with a source ID and optional query")
	}
	params := matcher.Parameters
	allowEmpty := false
	switch string(params.MatcherEnabled) {
	case "", "true":
	case "false":
		allowEmpty = true
	default:
		return nil, errors.New("matcherEnabled must be a boolean")
	}
	id := params.ID
	owner := 0
	if rest, qualified := strings.CutPrefix(id, "project:"); qualified {
		rawProject, local, found := strings.Cut(rest, ":")
		n, err := strconv.ParseInt(rawProject, 10, 32)
		if !found || err != nil || n < 1 || strconv.FormatInt(n, 10) != rawProject {
			return nil, errors.New("expected project:<positive project ID>:<source ID>")
		}
		owner, id = int(n), local
	}
	name, database := strings.CutPrefix(id, "database:")
	if !models.ValidCSVSourceName(name) {
		return nil, errors.New("expected a valid data source ID")
	}
	if binding == nil {
		binding = &models.CSVBinding{SourceProjectID: owner, Name: name, Where: string(params.Query), AllowEmpty: allowEmpty}
		if database {
			binding.Kind = "database"
		}
		return binding, nil
	}
	// Older exports supply an unqualified ID and the engine in metadata.
	legacyDatabase := owner == 0 && !database && binding.Kind == "database"
	if (!legacyDatabase && database != (binding.Kind == "database")) || binding.Name != name || binding.Where != string(params.Query) || binding.SourceProjectID != owner || binding.AllowEmpty != allowEmpty {
		return nil, errors.New("data-exists conflicts with the SuperMock data source binding")
	}
	return binding, nil
}

type wireTransformerParameters struct {
	RateLimitName string            `json:"rateLimitName,omitempty"`
	Disable       json.RawMessage   `json:"disableBodyFileTemplating,omitempty"`
	Files         map[string][]byte `json:"supermockBodyFiles,omitempty"`
	FileNames     []string          `json:"supermockFileNames,omitempty"`
}

type wireResponse struct {
	wireProxyFields
	Parameters   *wireTransformerParameters `json:"transformerParameters,omitempty"`
	Fault        models.ResponseFault       `json:"fault,omitempty"`
	ChunkedDelay *models.ChunkedDelay       `json:"chunkedDribbleDelay,omitempty"`
	Distribution *models.DelayDistribution  `json:"delayDistribution,omitempty"`
	Transformers []string                   `json:"transformers,omitempty"`
	Status       int                        `json:"status"`
	Headers      responseHeaders            `json:"headers,omitempty"`
	Delay        int                        `json:"fixedDelayMilliseconds,omitempty"`
	Body         *string                    `json:"body,omitempty"`
	JSON         json.RawMessage            `json:"jsonBody,omitempty"`
	Base64       *string                    `json:"base64Body,omitempty"`
	FileName     *string                    `json:"bodyFileName,omitempty"`
}
type wireEventListener struct {
	Name       string          `json:"name"`
	Parameters json.RawMessage `json:"parameters"`
}

type wireMapping struct {
	Actions       wirePostServeActions `json:"postServeActions,omitempty"`
	Listeners     []wireEventListener  `json:"serveEventListeners,omitempty"`
	ScenarioName  string               `json:"scenarioName,omitempty"`
	RequiredState string               `json:"requiredScenarioState,omitempty"`
	NewState      string               `json:"newScenarioState,omitempty"`
	Priority      *int32               `json:"priority,omitempty"`
	Name          string               `json:"name,omitempty"`
	ID            string               `json:"id,omitempty"`
	UUID          string               `json:"uuid,omitempty"`
	Metadata      json.RawMessage      `json:"metadata,omitempty"`
	Persistent    *bool                `json:"persistent,omitempty"`
	Request       *wireRequest         `json:"request"`
	Response      *wireResponse        `json:"response"`
}
type wireBundle struct {
	Mappings []wireMapping `json:"mappings"`
}

func wireRequestFromStub(s models.RestStub) (wireRequest, error) {
	var err error
	req := wireRequest{Method: s.Method, Path: wireURL(s.Path)}
	if s.RequestConditions != nil {
		if s.RequestConditions.MountebankCORS {
			return wireRequest{}, errors.New("Mountebank allowCORS cannot be exported as static WireMock mappings")
		}
		if s.RequestConditions.Mountebank != nil {
			return wireRequest{}, errors.New("Mountebank predicates cannot be exported as static WireMock mappings")
		}
		if s.RequestConditions.GraphQLQuery != nil {
			return wireRequest{}, errors.New("GraphQL query conditions cannot be exported as static WireMock mappings")
		}
		if len(s.RequestConditions.FoldedQueryParameters)+len(s.RequestConditions.FoldedFormParameters) > 0 {
			return wireRequest{}, errors.New("WireMock mappings require case-sensitive query and form field names")
		}
		if ip := s.RequestConditions.ClientIP; ip != nil {
			req.ClientIP, err = json.Marshal(ip)
			if err != nil {
				return wireRequest{}, err
			}
		}
		if credentials := s.RequestConditions.BasicAuthCredentials; credentials != nil {
			req.BasicAuthCredentials, err = json.Marshal(credentials)
			if err != nil {
				return wireRequest{}, err
			}
		}
		req.Headers = s.RequestConditions.Headers
		req.Cookies = s.RequestConditions.Cookies
		req.BodyPatterns = s.RequestConditions.BodyPatterns
		req.FormParameters = s.RequestConditions.FormParameters
		req.MultipartPatterns = s.RequestConditions.MultipartPatterns
	}
	if s.Path == anyURL {
		req.Path = ""
		if rule := s.URLCondition(); rule != nil {
			req.URL = wireURL(rule.EqualTo)
			req.Pattern = wireURL(rule.Matches)
			req.PathPattern = wireURL(rule.PathMatches)
			if req.PathPattern == "/" {
				req.Path, req.PathPattern = "/", ""
			}
		} else {
			req.Pattern = ".*"
		}
	}
	for _, segment := range strings.Split(s.Path, "/") {
		if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
			req.Path = ""
			req.Template = wireURL(s.Path)
			break
		}
	}
	if rule := s.URLCondition(); rule != nil && rule.PathTemplate != nil {
		req.Path = ""
		req.Template = wireURL(rule.PathTemplate.Template)
		req.PathParameters = rule.PathTemplate.Parameters
	}
	if s.QueryParams != "" {
		var query map[string]string
		if err := json.Unmarshal([]byte(s.QueryParams), &query); err != nil {
			return wireRequest{}, err
		}
		req.Query = make(map[string]models.StringMatcher, len(query))
		for k, v := range query {
			req.Query[k] = models.StringMatcher{EqualTo: &v}
		}
	}
	if s.RequestConditions != nil && len(s.RequestConditions.QueryParameters) > 0 {
		if req.Query == nil {
			req.Query = make(map[string]models.StringMatcher)
		}
		for k, matcher := range s.RequestConditions.QueryParameters {
			req.Query[k] = matcher
		}
	}
	return req, nil
}

func mappingFromStub(s models.RestStub) (wireMapping, error) {
	if err := validateRestStub(s); err != nil {
		return wireMapping{}, err
	}
	steps, err := models.ParseResponseSteps(s.ResponseSequence)
	if err != nil || len(steps) > 0 {
		return wireMapping{}, errors.New("response sequences cannot be exported as a static mapping")
	}
	req, err := wireRequestFromStub(s)
	if err != nil {
		return wireMapping{}, err
	}
	res := wireResponse{Fault: s.Fault, ChunkedDelay: s.ChunkedDelay, Status: s.ResponseStatus, Delay: s.ResponseDelayMs, Distribution: s.DelayDistribution, Headers: responseHeaders{}}
	if res.Status == 0 {
		res.Status = 200
	}
	if s.ResponseHeaders != "" {
		if err := json.Unmarshal([]byte(s.ResponseHeaders), &res.Headers); err != nil {
			return wireMapping{}, err
		}
	}
	defaultType := ""
	metadata := map[string]any{}
	if c := s.RequestConditions; c != nil {
		for key, value := range c.Metadata {
			metadata[key] = value
		}
	}
	switch s.Type {
	case identityType:
		if err := validateIdentity(s); err != nil {
			return wireMapping{}, err
		}
		res.Transformers = []string{s.ResponseBody}
	case fileTemplateType:
		if err := res.exportFiles(s.ResponseBody); err != nil {
			return wireMapping{}, err
		}
	case "proxy":
		proxy, err := parseProxyResponse(s.ResponseBody)
		if err != nil {
			return wireMapping{}, err
		}
		res.wireProxyFields = proxy.wireProxyFields
		if proxy.Templated {
			res.Transformers = []string{"response-template"}
		}
		if proxy.Rewrite {
			res.Transformers = append(res.Transformers, wireProxyRewrite)
			// Keep the flag for Runner configurations based on WireMock 3.
			metadata["supermockRewriteOriginHostname"] = true
		}
	case "json":
		res.JSON = json.RawMessage(s.ResponseBody)
		defaultType = "application/json"
	case "template":
		res.Transformers = []string{"response-template"}
		fallthrough
	case "text":
		res.Body = &s.ResponseBody
		defaultType = "text/plain; charset=utf-8"
	case "base64":
		res.Base64 = &s.ResponseBody
		defaultType = "application/octet-stream"
	default:
		return wireMapping{}, errors.New("scripted responses cannot be exported as a static mapping")
	}
	hasType := false
	if s.RateLimitName != nil {
		res.Transformers = append(res.Transformers, "rate-limit")
		if res.Parameters == nil {
			res.Parameters = &wireTransformerParameters{}
		}
		res.Parameters.RateLimitName = *s.RateLimitName
	}
	for key := range res.Headers {
		if strings.EqualFold(key, "Content-Type") {
			hasType = true
		}
	}
	if !hasType && defaultType != "" {
		res.Headers["Content-Type"] = []string{defaultType}
	}
	m := wireMapping{Name: s.Name, Priority: s.Priority, Request: &req, Response: &res}
	// Keep durable snapshots byte-compatible with previous exports.
	if s.MappingTemporary {
		persistent := false
		m.Persistent = &persistent
	}
	for _, hook := range s.Webhooks() {
		parameters, err := json.Marshal(hook)
		if err != nil {
			return wireMapping{}, err
		}
		m.Listeners = append(m.Listeners, wireEventListener{Name: "webhook", Parameters: parameters})
	}
	if c := s.RequestConditions; c != nil && c.Expression != nil {
		metadata["supermockExpression"] = *c.Expression
	}
	if c := s.RequestConditions; c != nil && c.PreferredMedia != nil {
		metadata["supermockPreferredMedia"] = c.PreferredMedia
	}
	if c := s.RequestConditions; c != nil && c.OpenAPIValidBody != nil {
		metadata["supermockOpenAPIValidBody"] = c.OpenAPIValidBody
	}
	if c := s.RequestConditions; c != nil && c.OpenAPIRequestError != nil {
		metadata["supermockOpenAPIRequestError"] = c.OpenAPIRequestError
	}
	if binding := s.CSVBinding(); binding != nil {
		// Preserve the native binding for older readers and engine selection.
		metadata["supermockDataSource"] = binding
		params := wireSourceQuery{ID: wireDataID(binding), Query: wireDataQuery(binding.Where)}
		if binding.AllowEmpty {
			params.MatcherEnabled = json.RawMessage("false")
		}
		req.CustomMatcher, err = json.Marshal(wireDataExists{Name: "data-exists", Parameters: params})
		if err != nil {
			return wireMapping{}, err
		}
	}
	if rules := s.StateMatchers(); len(rules) > 0 {
		if req.CustomMatcher == nil && literalStateKeys(rules) {
			req.CustomMatcher, err = encodeWireState(rules)
			if err != nil {
				return wireMapping{}, err
			}
		} else {
			// Cloud has one customMatcher slot and requires literal state keys.
			metadata["supermockStateMatchers"] = rules
		}
	}
	if ops := s.StateOperations(); len(ops) > 0 {
		parameters, err := encodeWireChanges(ops)
		if err != nil {
			return wireMapping{}, err
		}
		m.Listeners = append(m.Listeners, wireEventListener{Name: "change-state", Parameters: parameters})
	}
	if len(metadata) > 0 {
		m.Metadata, err = json.Marshal(metadata)
		if err != nil {
			return wireMapping{}, err
		}
	}
	if rule := s.ScenarioRule(); rule != nil {
		m.ScenarioName, m.RequiredState, m.NewState = rule.Name, rule.Required, rule.Next
	}
	return m, nil
}

func (m wireMapping) stub(project int) (models.RestStub, error) {
	req, res := m.Request, m.Response
	if res == nil || req == nil {
		return models.RestStub{}, errors.New("expected request and response objects")
	}
	path, urlRule, err := req.route()
	if err != nil {
		return models.RestStub{}, err
	}
	if req.Method == "" {
		req.Method = "ANY"
	}
	s := models.RestStub{Fault: res.Fault, ChunkedDelay: res.ChunkedDelay, Name: m.Name, Priority: m.Priority, ProjectId: project, Path: path, Method: req.Method, Type: "text", ResponseStatus: res.Status, ResponseDelayMs: res.Delay, DelayDistribution: res.Distribution, ResponseSequence: "[]"}
	var metadata map[string]json.RawMessage
	if len(m.Metadata) != 0 && json.Unmarshal(m.Metadata, &metadata) != nil {
		return s, errors.New("metadata must be a JSON object")
	}
	userMetadata := models.UserMetadata(metadata)
	rawBinding := metadata["supermockDataSource"]
	rawOps := metadata["supermockStateOperations"]
	expr := metadata["supermockExpression"]
	rawRules := metadata["supermockStateMatchers"]
	rawBodyRule := metadata["supermockOpenAPIValidBody"]
	rawError := metadata["supermockOpenAPIRequestError"]
	rawMedia := metadata["supermockPreferredMedia"]
	// Decode both webhook representations through the same validation path.
	if len(m.Actions) > 0 {
		m.Listeners = append(m.Listeners, m.Actions...)
	}
	if userMetadata != nil || req.CustomMatcher != nil || rawBodyRule != nil || rawMedia != nil || rawError != nil || expr != nil || len(m.Listeners) > 0 || req.BasicAuthCredentials != nil || req.ClientIP != nil || rawRules != nil || rawOps != nil || rawBinding != nil || urlRule != nil || len(req.Headers)+len(req.Cookies)+len(req.BodyPatterns)+len(req.FormParameters)+len(req.MultipartPatterns) > 0 || m.ScenarioName != "" || m.RequiredState != "" || m.NewState != "" {
		conditions, err := models.NewRequestConditions(req.Headers, req.Cookies, req.BodyPatterns)
		if err != nil {
			return s, err
		}
		conditions.ClientIP, err = models.ParseClientIPMatcher(req.ClientIP)
		if err != nil {
			return s, err
		}
		conditions.BasicAuthCredentials, err = models.ParseBasicAuthCredentials(req.BasicAuthCredentials)
		if err != nil {
			return s, err
		}
		conditions.Metadata = userMetadata
		s.RequestConditions = &conditions
		if rawMedia != nil {
			var rule models.PreferredMedia
			dec := json.NewDecoder(bytes.NewReader(rawMedia))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&rule); err != nil {
				return s, err
			}
			if err := rule.Validate(); err != nil {
				return s, err
			}
			conditions.PreferredMedia = &rule
		}
		if rawBodyRule != nil {
			if err := json.Unmarshal(rawBodyRule, &conditions.OpenAPIValidBody); err != nil || conditions.OpenAPIValidBody == nil {
				return s, errors.New("invalid OpenAPI request body condition")
			}
		}
		if rawError != nil {
			if err := json.Unmarshal(rawError, &conditions.OpenAPIRequestError); err != nil || conditions.OpenAPIRequestError == nil {
				return s, errors.New("invalid OpenAPI request error condition")
			}
		}
		if expr != nil {
			if err := json.Unmarshal(expr, &conditions.Expression); err != nil || conditions.Expression == nil {
				return s, errors.New("expected a request expression string")
			}
		}
		if rawRules != nil {
			dec := json.NewDecoder(bytes.NewReader(rawRules))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&conditions.StateMatchers); err != nil {
				return s, err
			}
		}
		if rawOps != nil {
			dec := json.NewDecoder(bytes.NewReader(rawOps))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&conditions.StateOperations); err != nil {
				return s, err
			}
		}
		conditions.FormParameters = req.FormParameters
		conditions.MultipartPatterns = req.MultipartPatterns
		if rawBinding != nil {
			dec := json.NewDecoder(bytes.NewReader(rawBinding))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&conditions.DataSource); err != nil || conditions.DataSource == nil {
				return s, errors.New("invalid CSV data source binding")
			}
		}
		if req.CustomMatcher != nil {
			if isWireState(req.CustomMatcher) {
				if rawRules != nil {
					return s, errors.New("require-state conflicts with supermockStateMatchers")
				}
				conditions.StateMatchers, err = decodeWireState(req.CustomMatcher)
			} else {
				conditions.DataSource, err = decodeWireDataExists(req.CustomMatcher, conditions.DataSource)
			}
			if err != nil {
				return s, err
			}
		}
		conditions.URL = urlRule
		if m.ScenarioName != "" || m.RequiredState != "" || m.NewState != "" {
			conditions.Scenario = &models.ScenarioRule{Name: m.ScenarioName, Required: m.RequiredState, Next: m.NewState}
			if err := conditions.Scenario.Validate(); err != nil {
				return s, err
			}
		}
	}
	if s.ResponseStatus == 0 {
		s.ResponseStatus = 200
	}
	for _, listener := range m.Listeners {
		switch listener.Name {
		case "webhook":
			var hook models.Webhook
			decoder := json.NewDecoder(bytes.NewReader(listener.Parameters))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&hook); err != nil {
				return s, err
			}
			s.RequestConditions.Webhooks = append(s.RequestConditions.Webhooks, hook)
		case "change-state":
			if rawOps != nil {
				return s, errors.New("change-state conflicts with supermockStateOperations")
			}
			ops, err := decodeWireChanges(listener.Parameters)
			if err != nil {
				return s, err
			}
			s.RequestConditions.StateOperations = append(s.RequestConditions.StateOperations, ops...)
		default:
			return s, errors.New("unsupported serve event listener")
		}
	}
	query := map[string]string{}
	for k, matcher := range req.Query {
		if matcher.EqualTo != nil && !matcher.CaseInsensitive {
			query[k] = *matcher.EqualTo
		} else {
			if s.RequestConditions == nil {
				s.RequestConditions = &models.RequestConditions{}
			}
			if s.RequestConditions.QueryParameters == nil {
				s.RequestConditions.QueryParameters = make(map[string]models.StringMatcher)
			}
			s.RequestConditions.QueryParameters[k] = matcher
		}
	}
	if res.Headers == nil {
		res.Headers = responseHeaders{}
	}
	headers, _ := json.Marshal(res.Headers)
	params, _ := json.Marshal(query)
	s.QueryParams, s.ResponseHeaders = string(params), string(headers)
	if s.Name == "" {
		s.Name = s.Method + " " + path
		if len(query) > 0 {
			s.Name += " " + s.QueryParams
		}
		if s.EffectivePriority() != 5 {
			s.Name += fmt.Sprintf(" (priority %d)", s.EffectivePriority())
		}
		if s.RequestConditions.Count() > 0 || s.ScenarioRule() != nil || s.CSVBinding() != nil {
			key := sha256.Sum256([]byte(importRouteKey(s)))
			s.Name += fmt.Sprintf(" (%x)", key[:12])
		}
	}
	bodies := 0
	if res.Body != nil {
		s.ResponseBody = *res.Body
		bodies++
	}
	if res.JSON != nil {
		s.Type = "json"
		s.ResponseBody = string(res.JSON)
		bodies++
	}
	if res.Base64 != nil {
		s.Type = "base64"
		s.ResponseBody = *res.Base64
		bodies++
	}
	if bodies > 1 {
		return s, errors.New("multiple response bodies")
	}
	rewrite := false
	for _, transformer := range res.Transformers {
		switch transformer {
		case oidcTransformer, samlTransformer:
			if bodies != 0 || res.FileName != nil || res.Base != nil || len(res.Transformers) != 1 {
				return s, errors.New("identity transformer requires a dedicated response")
			}
			s.Type, s.ResponseBody = identityType, transformer
		case wireProxyRewrite:
			if rewrite {
				return s, errors.New("proxied-hostname-rewrite may appear only once")
			}
			rewrite = true
		case "response-template":
			if s.Type == "template" || res.JSON != nil || res.Base64 != nil {
				return s, errors.New("response-template requires a text body and may appear only once")
			}
			s.Type = "template"
		case "rate-limit":
			if s.RateLimitName != nil || res.Parameters == nil || !models.ValidRateLimitName(res.Parameters.RateLimitName) {
				return s, errors.New("rate-limit requires a rateLimitName and may appear only once")
			}
			s.RateLimitName = &res.Parameters.RateLimitName
		default:
			return s, errors.New("unsupported response transformer")
		}
	}
	if err := res.storeFiles(&s); err != nil {
		return s, err
	}
	if res.Parameters != nil && s.RateLimitName == nil && (res.Parameters.RateLimitName != "" || res.FileName == nil) {
		return s, errors.New("rateLimitName requires the rate-limit transformer")
	}
	if err := res.applyProxy(&s, metadata, rewrite); err != nil {
		return s, err
	}
	s.MappingTemporary = m.Persistent != nil && !*m.Persistent
	return s, validateRestStub(s)
}

func (service *Rest) ExportWireMock(w http.ResponseWriter, r *http.Request) {
	stubs, err := service.stubProvider.Stubs(r.Context(), mux.Vars(r)["project_id"])
	if err != nil {
		http.Error(w, "cannot load stubs", 500)
		return
	}
	data, tag, err := wireSnapshot(stubs)
	if err != nil {
		http.Error(w, err.Error(), 422)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("ETag", tag)
	service.countMappingExport(r.Context())
	_, _ = w.Write(data)
}

func wireSnapshot(stubs []models.RestStub) ([]byte, string, error) {
	sort.SliceStable(stubs, func(i, j int) bool { return stubs[i].ID < stubs[j].ID })
	bundle := wireBundle{Mappings: make([]wireMapping, 0, len(stubs))}
	for _, s := range stubs {
		m, err := mappingFromStub(s)
		if err != nil {
			return nil, "", fmt.Errorf("%s: %w", s.Name, err)
		}
		bundle.Mappings = append(bundle.Mappings, m)
	}
	data, err := json.Marshal(bundle)
	if err != nil {
		return nil, "", err
	}
	data = append(data, '\n')
	return data, fmt.Sprintf("\"%x\"", sha256.Sum256(data)), nil
}

func (service *Rest) ImportWireMock(w http.ResponseWriter, r *http.Request) {
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "invalid project", 400)
		return
	}
	mappings, err := readWireImport(w, r)
	if err != nil {
		status := http.StatusBadRequest
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		http.Error(w, err.Error(), status)
		return
	}
	stubs, ok := validateWireMappings(w, project, mappings)
	if ok && service.checkProxyPermissions(w, project, stubs) {
		service.saveImportedStubs(w, r, stubs)
	}
}

func validateWireMappings(w http.ResponseWriter, project int, mappings []wireMapping) ([]models.RestStub, bool) {
	stubs, status, err := compileWireMappings(project, mappings)
	if err != nil {
		http.Error(w, err.Error(), status)
		return nil, false
	}
	return stubs, true
}

func compileWireMappings(project int, mappings []wireMapping) ([]models.RestStub, int, error) {
	stubs := make([]models.RestStub, 0, len(mappings))
	names, routes := map[string]bool{}, map[string]bool{}
	for i, m := range mappings {
		s, err := m.stub(project)
		if err != nil {
			return nil, 400, fmt.Errorf("mapping %d: %w", i+1, err)
		}
		key := importRouteKey(s)
		if names[s.Name] || routes[key] {
			return nil, 409, errors.New("duplicate mapping name or route")
		}
		names[s.Name], routes[key] = true, true
		stubs = append(stubs, s)
	}
	return stubs, 200, nil
}
