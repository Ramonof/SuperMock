package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type wireQuery struct {
	EqualTo *string `json:"equalTo"`
}
type wireRequest struct {
	Method   string               `json:"method"`
	Path     string               `json:"urlPath,omitempty"`
	Template string               `json:"urlPathTemplate,omitempty"`
	Query    map[string]wireQuery `json:"queryParameters,omitempty"`
}
type wireResponse struct {
	Transformers []string          `json:"transformers,omitempty"`
	Status       int               `json:"status"`
	Headers      map[string]string `json:"headers,omitempty"`
	Delay        int               `json:"fixedDelayMilliseconds,omitempty"`
	Body         *string           `json:"body,omitempty"`
	JSON         json.RawMessage   `json:"jsonBody,omitempty"`
	Base64       *string           `json:"base64Body,omitempty"`
}
type wireMapping struct {
	Name       string          `json:"name,omitempty"`
	ID         string          `json:"id,omitempty"`
	UUID       string          `json:"uuid,omitempty"`
	Metadata   json.RawMessage `json:"metadata,omitempty"`
	Persistent bool            `json:"persistent,omitempty"`
	Request    wireRequest     `json:"request"`
	Response   *wireResponse   `json:"response"`
}
type wireBundle struct {
	Mappings []wireMapping `json:"mappings"`
}

func mappingFromStub(s models.RestStub) (wireMapping, error) {
	if err := validateRestStub(s); err != nil {
		return wireMapping{}, err
	}
	steps, err := models.ParseResponseSteps(s.ResponseSequence)
	if err != nil || len(steps) > 0 {
		return wireMapping{}, errors.New("response sequences cannot be exported as a static mapping")
	}
	req := wireRequest{Method: s.Method, Path: s.Path}
	for _, segment := range strings.Split(s.Path, "/") {
		if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
			req.Path = ""
			req.Template = s.Path
			break
		}
	}
	if s.QueryParams != "" {
		var query map[string]string
		if err := json.Unmarshal([]byte(s.QueryParams), &query); err != nil {
			return wireMapping{}, err
		}
		req.Query = make(map[string]wireQuery, len(query))
		for k, v := range query {
			req.Query[k] = wireQuery{EqualTo: &v}
		}
	}
	res := wireResponse{Status: s.ResponseStatus, Delay: s.ResponseDelayMs, Headers: map[string]string{}}
	if res.Status == 0 {
		res.Status = 200
	}
	if s.ResponseHeaders != "" {
		if err := json.Unmarshal([]byte(s.ResponseHeaders), &res.Headers); err != nil {
			return wireMapping{}, err
		}
	}
	defaultType := ""
	switch s.Type {
	case "json":
		res.JSON = json.RawMessage(s.ResponseBody)
		defaultType = "application/json"
	case "template":
		res.Transformers = []string{"response-template"}
		if err := checkStaticHeaders(res.Headers); err != nil {
			return wireMapping{}, err
		}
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
	for key := range res.Headers {
		if strings.EqualFold(key, "Content-Type") {
			hasType = true
		}
	}
	if !hasType {
		res.Headers["Content-Type"] = defaultType
	}
	return wireMapping{Name: s.Name, Request: req, Response: &res}, nil
}

func checkStaticHeaders(headers map[string]string) error {
	for k, v := range headers {
		if strings.Contains(k, "{{") || strings.Contains(v, "{{") {
			return errors.New("templated response headers are unsupported")
		}
	}
	return nil
}

func (m wireMapping) stub(project int) (models.RestStub, error) {
	req, res := m.Request, m.Response
	if res == nil || (req.Path == "") == (req.Template == "") {
		return models.RestStub{}, errors.New("expected response and exactly one of urlPath or urlPathTemplate")
	}
	path := req.Path
	if req.Template != "" {
		path = req.Template
	}
	if req.Method == "" {
		req.Method = "ANY"
	}
	s := models.RestStub{Name: m.Name, ProjectId: project, Path: path, Method: req.Method, Type: "text", ResponseStatus: res.Status, ResponseDelayMs: res.Delay, ResponseSequence: "[]"}
	if s.ResponseStatus == 0 {
		s.ResponseStatus = 200
	}
	query := map[string]string{}
	for k, matcher := range req.Query {
		if matcher.EqualTo == nil {
			return s, errors.New("only equalTo query matchers are supported")
		}
		query[k] = *matcher.EqualTo
	}
	if res.Headers == nil {
		res.Headers = map[string]string{}
	}
	headers, _ := json.Marshal(res.Headers)
	params, _ := json.Marshal(query)
	s.QueryParams, s.ResponseHeaders = string(params), string(headers)
	if s.Name == "" {
		s.Name = s.Method + " " + path
		if len(query) > 0 {
			s.Name += " " + s.QueryParams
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
	if len(res.Transformers) > 0 {
		if len(res.Transformers) != 1 || res.Transformers[0] != "response-template" {
			return s, errors.New("unsupported response transformer")
		}
		if res.JSON != nil || res.Base64 != nil {
			return s, errors.New("response-template requires a text body")
		}
		if err := checkStaticHeaders(res.Headers); err != nil {
			return s, err
		}
		s.Type = "template"
	}
	return s, validateRestStub(s)
}

func (service *Rest) ExportWireMock(w http.ResponseWriter, r *http.Request) {
	stubs, err := service.stubProvider.Stubs(r.Context(), mux.Vars(r)["project_id"])
	if err != nil {
		http.Error(w, "cannot load stubs", 500)
		return
	}
	sort.SliceStable(stubs, func(i, j int) bool { return stubs[i].ID < stubs[j].ID })
	bundle := wireBundle{Mappings: make([]wireMapping, 0, len(stubs))}
	for _, s := range stubs {
		m, err := mappingFromStub(s)
		if err != nil {
			http.Error(w, fmt.Sprintf("%s: %v", s.Name, err), 422)
			return
		}
		bundle.Mappings = append(bundle.Mappings, m)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(bundle)
}

func (service *Rest) ImportWireMock(w http.ResponseWriter, r *http.Request) {
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "invalid project", 400)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 5<<20))
	if err != nil {
		http.Error(w, "cannot read mappings (5 MiB maximum)", 413)
		return
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || fields == nil {
		http.Error(w, "expected a WireMock mapping or mappings object", 400)
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var bundle wireBundle
	if _, bulk := fields["mappings"]; bulk {
		err = decoder.Decode(&bundle)
		if err == nil && bundle.Mappings == nil {
			err = errors.New("mappings must be an array")
		}
	} else {
		var m wireMapping
		err = decoder.Decode(&m)
		bundle.Mappings = []wireMapping{m}
	}
	if err != nil {
		http.Error(w, "invalid or unsupported WireMock mapping: "+err.Error(), 400)
		return
	}
	stubs := make([]models.RestStub, 0, len(bundle.Mappings))
	names, routes := map[string]bool{}, map[string]bool{}
	for i, m := range bundle.Mappings {
		s, err := m.stub(project)
		if err != nil {
			http.Error(w, fmt.Sprintf("mapping %d: %v", i+1, err), 400)
			return
		}
		key := strings.Join([]string{s.Path, s.Method, s.QueryParams}, "\x00")
		if names[s.Name] || routes[key] {
			http.Error(w, "duplicate mapping name or route", 409)
			return
		}
		names[s.Name], routes[key] = true, true
		stubs = append(stubs, s)
	}
	service.saveImportedStubs(w, r, stubs)
}
