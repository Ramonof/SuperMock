package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"SuperStub/internal/domain/models"
)

// RecordingRules is immutable after compilation and shared by all requests.
type RecordingRules struct{ rules []recordingRule }
type recordingRule struct {
	filter   models.RestStub
	template wireRequest
}

func CompileRecordingRules(data []byte) (*RecordingRules, error) {
	type section struct {
		Request *wireRequest `json:"request"`
	}
	var input []struct {
		Filter   section `json:"filter"`
		Template section `json:"template"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if !json.Valid(data) || decoder.Decode(&input) != nil || len(input) == 0 || len(input) > 128 {
		return nil, errors.New("expected 1 to 128 recording rules with request matchers")
	}
	result := &RecordingRules{}
	for i, rule := range input {
		var filter wireRequest
		if rule.Filter.Request != nil {
			filter = *rule.Filter.Request
		}
		stub, err := recordingPattern(filter)
		if err != nil {
			return nil, fmt.Errorf("filter %d: %w", i+1, err)
		}
		patch := rule.Template.Request
		if patch == nil {
			return nil, fmt.Errorf("rule %d requires template.request", i+1)
		}
		if _, err = recordingPattern(*patch); err != nil {
			return nil, fmt.Errorf("template %d: %w", i+1, err)
		}
		raw, _ := json.Marshal(rule)
		captures, err := recordingCaptures(patch)
		if err != nil {
			return nil, fmt.Errorf("template %d: %w", i+1, err)
		}
		if bytes.Count(raw, []byte("{{")) != len(captures) {
			return nil, errors.New("unsupported recording macro")
		}
		result.rules = append(result.rules, recordingRule{stub, *patch})
	}
	return result, nil
}

func recordingPattern(req wireRequest) (models.RestStub, error) {
	if req.CustomMatcher != nil {
		return models.RestStub{}, errors.New("recording rules cannot query data sources")
	}
	return (wireMapping{Name: "recording rule", Request: &req, Response: &wireResponse{Status: 200}}).stub(1)
}

func recordingMatches(s models.RestStub, r *http.Request, target requestTarget, body *models.RequestBody) bool {
	return (s.Method == "ANY" || s.Method == r.Method) && matchesStubURL(s, r.URL.Path, target) &&
		matchesQuery(s.QueryParams, r.URL.Query()) && s.RequestConditions.MatchesRequestFields(r) &&
		(!s.MatchesRawBody() || body.Matches(s.RequestConditions))
}

func applyRecordingPatch(dst *wireRequest, patch wireRequest) {
	if patch.Method != "" {
		dst.Method = patch.Method
	}
	if patch.URL != "" || patch.Path != "" || patch.Template != "" || patch.Pattern != "" || patch.PathPattern != "" {
		dst.URL, dst.Path, dst.Template, dst.Pattern, dst.PathPattern = patch.URL, patch.Path, patch.Template, patch.Pattern, patch.PathPattern
		dst.PathParameters = patch.PathParameters
	}
	if patch.BodyPatterns != nil {
		dst.BodyPatterns = slices.Clone(patch.BodyPatterns)
	}
	if patch.MultipartPatterns != nil {
		dst.MultipartPatterns = patch.MultipartPatterns
	}
	if patch.ClientIP != nil {
		dst.ClientIP = patch.ClientIP
	}
	if patch.BasicAuthCredentials != nil {
		dst.BasicAuthCredentials = patch.BasicAuthCredentials
	}
	merge := func(target *map[string]models.StringMatcher, source map[string]models.StringMatcher, header bool) {
		if len(source) == 0 {
			return
		}
		out := maps.Clone(*target)
		if out == nil {
			out = map[string]models.StringMatcher{}
		}
		for key, value := range source {
			if header {
				key = http.CanonicalHeaderKey(key)
			}
			out[key] = value
		}
		*target = out
	}
	merge(&dst.Headers, patch.Headers, true)
	merge(&dst.Cookies, patch.Cookies, false)
	merge(&dst.Query, patch.Query, false)
	merge(&dst.FormParameters, patch.FormParameters, false)
}

func (rules *RecordingRules) transform(m *wireMapping, r *http.Request, target requestTarget, data []byte) (bool, error) {
	body := models.NewRequestBody(data, r.Header.Get("Content-Type"))
	var patch wireRequest
	applied := false
	for _, rule := range rules.rules {
		if recordingMatches(rule.filter, r, target, body) {
			applyRecordingPatch(&patch, rule.template)
			applied = true
		}
	}
	if !applied {
		return true, nil
	}
	// Resolve only the winning matchers. A rule may override an earlier
	// capture of a field that is absent on this request.
	captures, err := recordingCaptures(&patch)
	if err != nil {
		return false, err
	}
	for _, capture := range captures {
		err = capture.apply(&patch, r, body)
		if errors.Is(err, errMissingRecordedValue) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	applyRecordingPatch(m.Request, patch)
	stub, err := m.stub(1)
	if err != nil {
		return false, err
	}
	if !recordingMatches(stub, r, target, body) {
		return false, nil
	}
	m.Name = recordedStubName(stub, target.full)
	return true, nil
}
