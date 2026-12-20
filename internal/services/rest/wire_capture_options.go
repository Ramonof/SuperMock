package rest

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"golang.org/x/net/http/httpguts"
)

type captureHeaderOptions struct {
	CaseInsensitive bool `json:"caseInsensitive,omitempty"`
}

type captureSpec struct {
	allHeaders bool
	excluded   map[string]bool
	body       *models.RecordingBodyPattern
	filter     *models.RestStub
	headers    map[string]captureHeaderOptions
}

func (opts wireRecordingOptions) compile() (captureSpec, error) {
	spec := captureSpec{allHeaders: opts.AllHeaders}
	for _, name := range opts.Transformers {
		if strings.TrimSpace(name) == "" || strings.ContainsRune(name, 0) {
			return spec, errors.New("invalid recording transformer name")
		}
	}
	if opts.AllHeaders && opts.Headers != nil || !opts.AllHeaders && opts.ExcludeHeaders != nil {
		return spec, errors.New("captureAllHeaders conflicts with captureHeaders and is required by excludeHeaders")
	}
	if opts.Headers != nil {
		spec.headers = make(map[string]captureHeaderOptions)
	}
	if opts.AllHeaders {
		spec.excluded = make(map[string]bool)
		for _, name := range opts.ExcludeHeaders {
			key := http.CanonicalHeaderKey(name)
			if len(name) > 255 || !httpguts.ValidHeaderFieldName(name) || spec.excluded[key] {
				return spec, errors.New("invalid excluded header")
			}
			spec.excluded[key] = true
		}
	}
	if opts.Body != nil {
		if !opts.Body.Valid() {
			return spec, errors.New("invalid request body matcher")
		}
		spec.body = opts.Body
	}
	if opts.Filters != nil {
		filter, err := recordingPattern(*opts.Filters)
		if err != nil {
			return spec, err
		}
		spec.filter = &filter
	}
	for name, options := range opts.Headers {
		key := http.CanonicalHeaderKey(name)
		_, seen := spec.headers[key]
		// Never restore credentials or hop-by-hop fields removed by the proxy.
		if seen || !recordableHeader(key) {
			return spec, errors.New("invalid recording header")
		}
		spec.headers[key] = options
	}
	return spec, nil
}

func (spec captureSpec) matches(req *http.Request, target requestTarget, body []byte) bool {
	return spec.filter == nil || recordingMatches(*spec.filter, req, target, models.NewRequestBody(body, req.Header.Get("Content-Type")))
}

func (spec captureSpec) capture(m *wireMapping, req *http.Request, target requestTarget, body []byte) error {
	if len(body) > 0 {
		var pattern models.RecordingBodyPattern
		if spec.body != nil {
			pattern = *spec.body
		}
		m.Request.BodyPatterns = []models.BodyMatcher{pattern.Capture(body, req.Header.Get("Content-Type"))}
	}
	headers := spec.headers
	source := req.Header
	if spec.allHeaders {
		headers = make(map[string]captureHeaderOptions)
		source = recordingRequestHeaders(req.Header)
		for name := range source {
			key := http.CanonicalHeaderKey(name)
			if !spec.excluded[key] && recordableHeader(key) && !sensitiveCaptureHeader(key) {
				headers[key] = captureHeaderOptions{}
			}
		}
	}
	// An explicit selection replaces the matchers from the active session.
	// Without an override a snapshot retains its staged request criteria.
	if headers != nil {
		m.Request.Headers = nil
	}
	for key, option := range headers {
		values := source.Values(key)
		if len(values) == 0 {
			continue
		}
		var matcher models.StringMatcher
		for _, value := range values {
			if !utf8.ValidString(value) {
				return errors.New("invalid header value")
			}
			item := models.StringMatcher{EqualTo: &value, CaseInsensitive: option.CaseInsensitive}
			if len(values) == 1 {
				matcher = item
			} else {
				matcher.HasExactly = append(matcher.HasExactly, item)
			}
		}
		if m.Request.Headers == nil {
			m.Request.Headers = map[string]models.StringMatcher{}
		}
		m.Request.Headers[key] = matcher
	}
	// Distinct header values must not share a name when duplicates are ignored.
	stub, err := m.stub(1)
	if err != nil {
		return err
	}
	m.Name = recordedStubName(stub, target.full)
	return nil
}

func recordableHeader(key string) bool {
	return len(key) <= 255 && httpguts.ValidHeaderFieldName(key) && key != "Host" && key != "X-Api-Key" && key != "Set-Cookie" && !strings.EqualFold(key, recorderHop) && len(recordingRequestHeaders(http.Header{key: {"test"}})) != 0
}

// Automatic selection must also avoid common application credential fields.
// Explicit selections still use the proxy's mandatory exclusions.
var captureNameCleaner = strings.NewReplacer("-", "", "_", "")

func sensitiveCaptureHeader(name string) bool {
	normalized := captureNameCleaner.Replace(strings.ToLower(name))
	for _, part := range []string{"authorization", "cookie", "apikey", "token", "secret", "password", "signature", "credential", "sessionid", "csrf", "xsrf", "jwt", "authkey", "authuser"} {
		if strings.Contains(normalized, part) {
			return true
		}
	}
	return false
}
