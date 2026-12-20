package rest

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"

	"SuperStub/internal/domain/models"
)

var errMissingRecordedValue = errors.New("no scalar value to record")

var recordedValueToken = regexp.MustCompile(`^\{\{\s*recordedValue\s*\}\}$`)

type recordingCapture struct {
	field, name string
	index       int
}

func recordingCaptures(req *wireRequest) ([]recordingCapture, error) {
	var captures []recordingCapture
	for field, matchers := range map[string]map[string]models.StringMatcher{
		"header": req.Headers, "cookie": req.Cookies, "query": req.Query, "form": req.FormParameters, "path": req.PathParameters,
	} {
		for name, matcher := range matchers {
			operand, singular := matcher.RecordingOperand()
			if operand == nil || !recordedValueToken.MatchString(*operand) {
				continue
			}
			if !singular {
				return nil, errors.New("recordedValue requires a single JSONPath location")
			}
			captures = append(captures, recordingCapture{field: field, name: name})
		}
	}
	for i, matcher := range req.BodyPatterns {
		operand, singular := matcher.RecordingOperand()
		if operand == nil || !recordedValueToken.MatchString(*operand) {
			continue
		}
		if !singular {
			return nil, errors.New("recordedValue requires a single JSONPath location")
		}
		captures = append(captures, recordingCapture{field: "bodyPatterns", name: strconv.Itoa(i), index: i})
	}
	return captures, nil
}

func resolveRecordingCaptures(patch *wireRequest, r *http.Request, body *models.RequestBody) error {
	captures, err := recordingCaptures(patch)
	if err != nil {
		return err
	}
	var pathValues map[string]string
	for _, capture := range captures {
		if capture.field == "path" && pathValues == nil {
			template, err := models.NewPathTemplateURL(string(patch.Template), nil)
			if err != nil {
				return err
			}
			// Decode only after splitting on real path separators, as in dispatch.
			pathValues = template.PathTemplate.Values(r.URL.EscapedPath())
		}
		if err := capture.apply(patch, r, body, pathValues); err != nil {
			return fmt.Errorf("cannot resolve recordedValue for %s %s: %w", capture.field, capture.name, err)
		}
	}
	return nil
}

// Resolve against a fresh request map. Never splice a recorded value into
// JSON source, evaluate it as a template or mutate the shared rule.
func (capture recordingCapture) apply(dst *wireRequest, r *http.Request, body *models.RequestBody, pathValues map[string]string) error {
	name := capture.name
	var fields map[string]models.StringMatcher
	var values []string
	switch capture.field {
	case "bodyPatterns":
		matcher, ok := body.CaptureOperand(dst.BodyPatterns[capture.index])
		if !ok {
			return errMissingRecordedValue
		}
		dst.BodyPatterns[capture.index] = matcher
		return nil
	case "header":
		name = http.CanonicalHeaderKey(name)
		fields, values = dst.Headers, r.Header.Values(name)
		if name == "Host" {
			values = []string{r.Host}
		}
	case "path":
		fields = dst.PathParameters
		if value, ok := pathValues[name]; ok {
			values = []string{value}
		}
	case "form":
		fields, values = dst.FormParameters, body.FormValues(name)
	case "query":
		fields, values = dst.Query, r.URL.Query()[name]
	case "cookie":
		fields = dst.Cookies
		if cookie, err := r.Cookie(name); err == nil {
			values = []string{cookie.Value}
		}
	}
	matcher, ok := fields[name].CaptureFieldOperand(values)
	if !ok {
		return errMissingRecordedValue
	}
	fields[name] = matcher
	return nil
}
