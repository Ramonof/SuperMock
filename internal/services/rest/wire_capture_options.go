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
	body    models.RecordingBodyPattern
	filter  *models.RestStub
	headers map[string]captureHeaderOptions
}

func (opts wireRecordingOptions) compile() (captureSpec, error) {
	spec := captureSpec{headers: map[string]captureHeaderOptions{}}
	if opts.Body != nil {
		if !opts.Body.Valid() {
			return spec, errors.New("invalid request body matcher")
		}
		spec.body = *opts.Body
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
		if seen || len(name) > 255 || !httpguts.ValidHeaderFieldName(name) || len(recordingRequestHeaders(http.Header{key: {"test"}})) == 0 ||
			key == "Host" || key == "X-Api-Key" || key == "Set-Cookie" || strings.EqualFold(key, recorderHop) {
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
		m.Request.BodyPatterns = []models.BodyMatcher{spec.body.Capture(body, req.Header.Get("Content-Type"))}
	}
	for key, option := range spec.headers {
		values := req.Header.Values(key)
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
