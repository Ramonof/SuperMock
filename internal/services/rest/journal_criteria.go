package rest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"

	"SuperStub/internal/domain/models"
)

// Match the always-recorded route before pagination, even if optional
// request URL capture is off. Combine with any data-exists predicate.
type journalRoute struct {
	urlPath      *models.URLCondition
	method, path *regexp.Regexp
	next         models.JournalMatcher
}

func (m *journalRoute) NeedsRequestBody() bool {
	reader, ok := m.next.(interface{ NeedsRequestBody() bool })
	return ok && reader.NeedsRequestBody()
}

func (m *journalRoute) MatchRecord(ctx context.Context, row models.RestRequestLog) (bool, error) {
	if m.method != nil && !m.method.MatchString(row.Method) || m.path != nil && !m.path.MatchString(row.Path) {
		return false, nil
	}
	if m.urlPath != nil && !m.urlPath.Accepts(row.Path, "") {
		return false, nil
	}
	if m.next != nil {
		return m.next.MatchRecord(ctx, row)
	}
	return true, nil
}

// Reading accepts pagination in the URL. Criteria come from exactly one source.
func (s *Rest) requestJournalOptions(w http.ResponseWriter, r *http.Request, filtersOnly bool) (journalOptions, error) {
	if r.Method != http.MethodPost || r.ContentLength == 0 {
		return parseJournalQuery(r.URL.RawQuery, filtersOnly)
	}
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return journalOptions{}, err
	}
	for key := range params {
		if filtersOnly || (key != "view" && key != "limit") {
			return journalOptions{}, errors.New("send request criteria either in the URL or in the JSON body")
		}
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') {
		return journalOptions{}, errors.New("expected a JSON criteria object")
	}
	seen := map[string]bool{}
	var credentials *models.BasicAuthCredentials
	var binding *models.CSVBinding
	var state []models.StateMatcher
	var route journalRoute
	for dec.More() {
		token, err = dec.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] {
			return journalOptions{}, errors.New("invalid or duplicate request criterion")
		}
		seen[key] = true
		var raw json.RawMessage
		if err = dec.Decode(&raw); err != nil {
			return journalOptions{}, errors.New("invalid request criterion")
		}
		switch key {
		case "methodPattern", "pathPattern":
			var pattern string
			if filtersOnly || json.Unmarshal(raw, &pattern) != nil || pattern == "" || len(pattern) > 4096 {
				return journalOptions{}, errors.New("expected a nonempty journal search pattern up to 4096 bytes")
			}
			compiled, err := regexp.Compile(pattern)
			if err != nil {
				return journalOptions{}, errors.New("invalid journal regular expression")
			}
			if key == "methodPattern" {
				route.method = compiled
			} else {
				route.path = compiled
			}
		case "customMatcher":
			if isWireState(raw) {
				state, err = decodeWireState(raw)
			} else {
				binding, err = decodeWireDataExists(raw, nil)
			}
			if err != nil {
				return journalOptions{}, err
			}
		case "basicAuthCredentials":
			credentials, err = models.ParseBasicAuthCredentials(raw)
			if err != nil {
				return journalOptions{}, err
			}
		case "clientIp", "headers", "cookies", "queryParameters", "formParameters", "pathParameters", "bodyPatterns", "multipartPatterns":
			params.Set(key, string(raw))
		case "method", "url", "urlPath", "urlPattern", "urlPathPattern", "urlPathTemplate", "host", "scheme":
			var value string
			if json.Unmarshal(raw, &value) != nil || value == "" {
				return journalOptions{}, errors.New("expected a nonempty string criterion")
			}
			if key != "method" || value != "ANY" {
				params.Set(key, value)
			}
		case "port":
			var port int
			if json.Unmarshal(raw, &port) != nil {
				return journalOptions{}, errors.New("port must be an integer")
			}
			params.Set(key, string(raw))
		default:
			return journalOptions{}, errors.New("unsupported request criterion")
		}
	}
	if _, err = dec.Token(); err != nil || dec.Decode(new(any)) != io.EOF {
		return journalOptions{}, errors.New("expected a single JSON criteria object")
	}
	options, err := parseJournalValues(params, filtersOnly)
	if err == nil && credentials != nil {
		if options.filter.Rules == nil {
			options.filter.Rules = &models.RequestConditions{}
		}
		options.filter.Rules.BasicAuthCredentials = credentials
	}
	if err == nil && len(state) > 0 {
		options.filter.Custom, err = s.journalStateFilter(r, state, options.filter.Rules)
	}
	if err == nil && binding != nil {
		if binding.AllowEmpty {
			// A disabled existence check adds no restriction and must not
			// satisfy the nonempty filter guard on a journal deletion.
			_, err = parseCSVFilter(binding)
		} else {
			options.filter.Custom, err = s.journalDataExists(r, binding, options.filter.Rules)
		}
	}
	if err == nil && (route.method != nil || route.path != nil) {
		route.next = options.filter.Custom
		options.filter.Custom = &route
	}
	return options, err
}
