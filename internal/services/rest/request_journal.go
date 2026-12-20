package rest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
	"golang.org/x/net/http/httpguts"
)

type journalReader interface {
	FindRestRequests(context.Context, string, models.RequestLogFilter, int) ([]models.RestRequestLog, error)
	CountRestRequests(context.Context, string, models.RequestLogFilter) (int64, error)
}

type journalResetter interface {
	ResetRestRequests(context.Context, string) error
}

type journalEntryDeleter interface {
	DeleteRestRequest(context.Context, int, int64) (bool, error)
}

type journalEntryReader interface {
	GetRestRequest(context.Context, int, int64) (*models.RestRequestLog, error)
}

type filteredJournalDeleter interface {
	DeleteFilteredRestRequests(context.Context, string, models.RequestLogFilter) (int64, error)
}

func (service *Rest) DeleteFilteredRestRequests(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	options, err := service.requestJournalOptions(w, r, true)
	if errors.Is(err, errJournalDatabaseAccess) {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if err != nil || options.filter == (models.RequestLogFilter{}) {
		http.Error(w, "provide one or more valid request filters in the URL or a JSON object", http.StatusBadRequest)
		return
	}
	store, ok := service.stubProvider.(filteredJournalDeleter)
	if !ok {
		http.Error(w, "request logging unavailable", http.StatusInternalServerError)
		return
	}
	count, err := store.DeleteFilteredRestRequests(r.Context(), mux.Vars(r)["project_id"], options.filter)
	if err != nil {
		http.Error(w, "failed to delete filtered requests", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]int64{"deleted": count})
}

func journalEntryIDs(w http.ResponseWriter, r *http.Request) (int, int64, bool) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return 0, 0, false
	}
	vars := mux.Vars(r)
	project, projectErr := strconv.Atoi(vars["project_id"])
	id, idErr := strconv.ParseInt(vars["request_id"], 10, 64)
	if projectErr != nil || project < 1 || idErr != nil || id < 1 || r.URL.RawQuery != "" {
		http.Error(w, "expected positive project and request IDs without filters", http.StatusBadRequest)
		return 0, 0, false
	}
	return project, id, true
}

func (service *Rest) GetRestRequest(w http.ResponseWriter, r *http.Request) {
	project, id, ok := journalEntryIDs(w, r)
	if !ok {
		return
	}
	store, ok := service.stubProvider.(journalEntryReader)
	if !ok {
		http.Error(w, "request logging unavailable", http.StatusInternalServerError)
		return
	}
	entry, err := store.GetRestRequest(r.Context(), project, id)
	if err != nil {
		http.Error(w, "failed to read request log entry", http.StatusInternalServerError)
		return
	}
	if entry == nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, entry)
}

func (service *Rest) DeleteRestRequest(w http.ResponseWriter, r *http.Request) {
	project, id, ok := journalEntryIDs(w, r)
	if !ok {
		return
	}
	store, ok := service.stubProvider.(journalEntryDeleter)
	if !ok {
		http.Error(w, "request logging unavailable", http.StatusInternalServerError)
		return
	}
	deleted, err := store.DeleteRestRequest(r.Context(), project, id)
	if err != nil {
		http.Error(w, "failed to delete request log entry", http.StatusInternalServerError)
		return
	}
	if !deleted {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (service *Rest) ResetRestRequestLogs(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		http.Error(w, "reset applies to the entire project journal and accepts no filters", http.StatusBadRequest)
		return
	}
	journal, ok := service.stubProvider.(journalResetter)
	if !ok {
		http.Error(w, "request logging unavailable", http.StatusInternalServerError)
		return
	}
	if err := journal.ResetRestRequests(r.Context(), mux.Vars(r)["project_id"]); err != nil {
		http.Error(w, "failed to reset request log", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type journalOptions struct {
	filter models.RequestLogFilter
	limit  int
	count  bool
}

func journalHostname(value string) (string, error) {
	if addr, err := netip.ParseAddr(value); err == nil {
		return addr.String(), nil
	}
	if host, ok := strings.CutPrefix(value, "["); ok && strings.HasSuffix(host, "]") {
		if addr, err := netip.ParseAddr(strings.TrimSuffix(host, "]")); err == nil && addr.Is6() {
			return addr.String(), nil
		}
	}
	if value == "" || !httpguts.ValidHostHeader(value) || strings.ContainsAny(value, ":@[]") {
		return "", errors.New("host must be a hostname or IP address without a port")
	}
	return strings.ToLower(value), nil
}

func parseJournalPatterns[T any](value string) ([]T, error) {
	if !utf8.ValidString(value) {
		return nil, errors.New("patterns must be valid UTF-8")
	}
	var patterns []T
	if err := json.Unmarshal([]byte(value), &patterns); err != nil {
		return nil, err
	}
	if len(patterns) == 0 {
		return nil, errors.New("provide a nonempty array of matchers")
	}
	return patterns, nil
}

func parseJournalQuery(raw string, filtersOnly bool) (journalOptions, error) {
	params, err := url.ParseQuery(raw)
	if err != nil {
		return journalOptions{}, errors.New("invalid request log query")
	}
	return parseJournalValues(params, filtersOnly)
}

func parseJournalValues(params url.Values, filtersOnly bool) (journalOptions, error) {
	options := journalOptions{limit: 100}
	var err error
	var pathTemplate string
	var pathParams map[string]models.StringMatcher
	for key, values := range params {
		if len(values) != 1 || values[0] == "" {
			return options, errors.New("each request log parameter must have one nonempty value")
		}
		value := values[0]
		if filtersOnly && (key == "limit" || key == "view") {
			return options, errors.New("limit and view apply only when reading the journal")
		}
		switch key {
		case "clientIp":
			if !utf8.ValidString(value) {
				return options, errors.New("clientIp matcher must be valid UTF-8")
			}
			matcher, err := models.ParseClientIPMatcher(json.RawMessage(value))
			if err != nil {
				return options, err
			}
			if options.filter.Rules == nil {
				options.filter.Rules = &models.RequestConditions{}
			}
			options.filter.Rules.ClientIP = matcher
		case "scheme":
			if value != "http" && value != "https" {
				return options, errors.New("scheme must be http or https")
			}
			options.filter.Scheme = value
		case "host":
			options.filter.Host, err = journalHostname(value)
			if err != nil {
				return options, err
			}
		case "port":
			port, err := strconv.ParseUint(value, 10, 16)
			if err != nil || port == 0 {
				return options, errors.New("port must be between 1 and 65535")
			}
			options.filter.Port = int(port)
		case "url", "urlPath", "urlPattern", "urlPathPattern", "urlPathTemplate":
			if options.filter.Rules == nil {
				options.filter.Rules = &models.RequestConditions{}
			}
			if options.filter.Rules.URL != nil || pathTemplate != "" {
				return options, errors.New("provide only one recorded URL matcher")
			}
			if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
				return options, errors.New("invalid recorded URL matcher")
			}
			if key == "urlPathTemplate" || (key == "urlPathPattern" && params.Has("pathParameters")) {
				pathTemplate = value
				continue
			}
			var rule *models.URLCondition
			switch key {
			case "url", "urlPath":
				rule, err = models.NewExactURL(value)
				if err == nil && key == "urlPath" {
					if strings.Contains(value, "?") {
						return options, errors.New("urlPath cannot contain a query")
					}
					rule, err = models.NewURLPattern(regexp.QuoteMeta(value), true)
				}
			default:
				rule, err = models.NewURLPattern(value, key == "urlPathPattern")
			}
			if err != nil {
				return options, err
			}
			options.filter.Rules.URL = rule
		case "headers", "queryParameters", "cookies", "formParameters", "pathParameters":
			var fields map[string]models.StringMatcher
			if !utf8.ValidString(value) {
				return options, errors.New("field matchers must be valid UTF-8")
			}
			if err := json.Unmarshal([]byte(value), &fields); err != nil {
				return options, err
			}
			if len(fields) == 0 {
				return options, errors.New("provide at least one named field matcher")
			}
			if options.filter.Rules == nil {
				options.filter.Rules = &models.RequestConditions{}
			}
			switch key {
			case "pathParameters":
				pathParams = fields
			case "headers":
				normalized, err := models.NewRequestConditions(fields, nil, nil)
				if err != nil {
					return options, err
				}
				options.filter.Rules.Headers = normalized.Headers
			case "cookies":
				normalized, err := models.NewRequestConditions(nil, fields, nil)
				if err != nil {
					return options, err
				}
				options.filter.Rules.Cookies = normalized.Cookies
			default:
				for name := range fields {
					if name == "" || strings.ContainsRune(name, 0) {
						return options, errors.New("invalid parameter name")
					}
				}
				if key == "formParameters" {
					options.filter.Rules.FormParameters = fields
				} else {
					options.filter.Rules.QueryParameters = fields
				}
			}
		case "bodyPatterns", "multipartPatterns":
			if options.filter.Rules == nil {
				options.filter.Rules = &models.RequestConditions{}
			}
			if key == "multipartPatterns" {
				options.filter.Rules.MultipartPatterns, err = parseJournalPatterns[models.MultipartPattern](value)
			} else {
				options.filter.Rules.BodyPatterns, err = parseJournalPatterns[models.BodyMatcher](value)
			}
			if err != nil {
				return options, err
			}
		case "search", "bodyContains":
			if (key == "search" && strings.TrimSpace(value) == "") || strings.ContainsRune(value, 0) || !utf8.ValidString(value) {
				return options, errors.New("search must contain text")
			}
			if key == "bodyContains" {
				options.filter.BodyContains = value
			} else {
				options.filter.Search = value
			}
		case "limit":
			options.limit, err = strconv.Atoi(value)
			if err != nil || options.limit < 1 || options.limit > 500 {
				return options, errors.New("limit must be between 1 and 500")
			}
		case "method":
			options.filter.Method = strings.ToUpper(value)
		case "path":
			if !strings.HasPrefix(value, "/") {
				return options, errors.New("path must start with /")
			}
			options.filter.Path = value
		case "protocol":
			if value != "grpc" && value != "http" {
				return options, errors.New("protocol must be grpc or http")
			}
			options.filter.Protocol = value
		case "grpcCode":
			code, err := strconv.Atoi(value)
			if err != nil || code < 0 || code > 16 {
				return options, errors.New("grpcCode must be between 0 and 16")
			}
			options.filter.GrpcCode = &code
		case "status":
			options.filter.Status, err = strconv.Atoi(value)
			if err != nil || options.filter.Status < 100 || options.filter.Status > 599 {
				return options, errors.New("status must be between 100 and 599")
			}
		case "matched":
			if value != "true" && value != "false" {
				return options, errors.New("matched must be true or false")
			}
			matched := value == "true"
			options.filter.Matched = &matched
		case "view":
			if value != "count" {
				return options, errors.New("supported view is count")
			}
			options.count = true
		default:
			return options, errors.New("unknown request log parameter")
		}
	}
	if pathTemplate != "" {
		options.filter.Rules.URL, err = models.NewPathTemplateURL(pathTemplate, pathParams)
		if err != nil {
			return options, err
		}
	} else if pathParams != nil {
		return options, errors.New("pathParameters require a URL path template")
	}
	return options, nil
}

func (service *Rest) GetRestRequestLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	options, err := service.requestJournalOptions(w, r, false)
	if errors.Is(err, errJournalDatabaseAccess) {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	journal, ok := service.stubProvider.(journalReader)
	if !ok {
		http.Error(w, "request logging unavailable", http.StatusInternalServerError)
		return
	}
	projectID := mux.Vars(r)["project_id"]
	var result any
	if options.count {
		var count int64
		count, err = journal.CountRestRequests(r.Context(), projectID, options.filter)
		result = map[string]int64{"count": count}
	} else {
		result, err = journal.FindRestRequests(r.Context(), projectID, options.filter, options.limit)
	}
	if err != nil {
		http.Error(w, "failed to load request logs", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(result)
}
