package rest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"SuperStub/internal/domain/models"
)

// A mapping describes matchers, not a live request. Only use literal values
// as input to filters and recordedValue, never invent samples for patterns.
func importRequest(req *wireRequest) (*http.Request, requestTarget, *models.RequestBody, error) {
	u := &url.URL{Path: string(req.Path)}
	if req.URL != "" {
		var err error
		u, err = url.ParseRequestURI(string(req.URL))
		if err != nil {
			return nil, requestTarget{}, nil, err
		}
	}
	r := &http.Request{URL: u, Method: req.Method, Header: make(http.Header)}
	values := func(matchers map[string]models.StringMatcher) url.Values {
		v := url.Values{}
		for key, m := range matchers {
			if m.EqualTo != nil {
				v.Set(key, *m.EqualTo)
			}
		}
		return v
	}
	if req.URL == "" {
		u.RawQuery = values(req.Query).Encode()
	}
	for key, v := range values(req.Headers) {
		r.Header.Set(key, v[0])
	}
	r.Host = r.Header.Get("Host")
	for key, v := range values(req.Cookies) {
		r.AddCookie(&http.Cookie{Name: key, Value: v[0]})
	}
	var data []byte
	if len(req.BodyPatterns) == 1 {
		var literal struct {
			EqualTo, EqualToJSON *string
			BinaryEqualTo        []byte
		}
		raw, err := json.Marshal(req.BodyPatterns[0])
		if err != nil {
			return nil, requestTarget{}, nil, err
		}
		if err = json.Unmarshal(raw, &literal); err != nil {
			return nil, requestTarget{}, nil, err
		}
		switch {
		case literal.EqualTo != nil:
			data = []byte(*literal.EqualTo)
		case literal.EqualToJSON != nil:
			data = []byte(*literal.EqualToJSON)
		default:
			data = literal.BinaryEqualTo
		}
	} else if len(req.FormParameters) > 0 {
		data = []byte(values(req.FormParameters).Encode())
		if r.Header.Get("Content-Type") == "" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	}
	return r, requestTarget{path: u.EscapedPath(), full: u.RequestURI()}, models.NewRequestBody(data, r.Header.Get("Content-Type")), nil
}

// Transform evaluates all filters against the original mapping, then applies
// the winning fields. Imported matchers may add criteria absent in the input.
func (items ImportMappings) Transform(rules *RecordingRules) error {
	if rules == nil {
		return nil
	}
	for i, m := range items {
		if _, err := m.stub(1); err != nil {
			return fmt.Errorf("mapping %d: %w", i+1, err)
		}
		r, target, body, err := importRequest(m.Request)
		if err != nil {
			return fmt.Errorf("mapping %d: %w", i+1, err)
		}
		var patch wireRequest
		for _, rule := range rules.rules {
			if r.URL.Path == "" && (rule.filter.Path != anyURL || rule.filter.URLCondition() != nil) {
				continue
			}
			if recordingMatches(rule.filter, r, target, body) {
				applyRecordingPatch(&patch, rule.template)
			}
		}
		captures, err := recordingCaptures(&patch)
		if err != nil {
			return err
		}
		for _, capture := range captures {
			if err = capture.apply(&patch, r, body); err != nil {
				return fmt.Errorf("mapping %d: cannot resolve recordedValue for %s %s: %w", i+1, capture.field, capture.name, err)
			}
		}
		// Header names in source mappings may use different casing.
		for key := range m.Request.Headers {
			canonical := http.CanonicalHeaderKey(key)
			if _, ok := patch.Headers[canonical]; ok && key != canonical {
				delete(m.Request.Headers, key)
			}
		}
		applyRecordingPatch(m.Request, patch)
	}
	return nil
}
