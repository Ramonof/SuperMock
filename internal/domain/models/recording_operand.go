package models

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// RecordingOperand exposes only the literal right-hand side of an equality
// matcher. Selectors that return lists cannot identify a single source value.
func (m BodyMatcher) RecordingOperand() (operand *string, singular bool) {
	if p := m.jsonPath; p != nil && p.value != nil {
		return p.value.text.EqualTo, p.expr.Normal()
	}
	if p := m.xmlPath; p != nil && p.text != nil {
		return p.text.EqualTo, true
	}
	return m.text.EqualTo, true
}

// CaptureOperand returns a new matcher. A rule may serve concurrent requests,
// so neither the selector nor the original literal can be modified in place.
func (b *RequestBody) CaptureOperand(m BodyMatcher) (BodyMatcher, bool) {
	operand, singular := m.RecordingOperand()
	if operand == nil || !singular {
		return BodyMatcher{}, false
	}
	if p := m.xmlPath; p != nil {
		value, ok := p.recordingValue(b.input.xmlDocument(false))
		if !ok {
			return BodyMatcher{}, false
		}
		path := *p
		text := *p.text
		text.EqualTo = &value
		path.text = &text
		path.source, ok = recordedSelectorSource(p.source, value)
		return BodyMatcher{xmlPath: &path}, ok
	}
	if m.jsonPath == nil {
		raw := b.input.body
		if len(raw) == 0 || !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
			return BodyMatcher{}, false
		}
		value := string(raw)
		m.text.EqualTo = &value
		return m, true
	}
	// Use the same representation as the equality predicate during playback.
	input := &b.input
	if !input.pathParsed {
		input.pathValue, input.pathErr = parsePathDocument(input.body)
		input.pathParsed = true
	}
	if input.pathErr != nil {
		return BodyMatcher{}, false
	}
	selected, ok := m.jsonPath.expr.FirstFound(input.pathValue)
	if !ok {
		return BodyMatcher{}, false
	}
	switch selected.(type) {
	case nil, []any, map[string]any:
		return BodyMatcher{}, false
	}
	value, ok := pathValueString(selected)
	if !ok {
		return BodyMatcher{}, false
	}
	path := *m.jsonPath
	predicate := *path.value
	predicate.text.EqualTo = &value
	path.value = &predicate
	path.source, ok = recordedSelectorSource(path.source, value)
	return BodyMatcher{jsonPath: &path}, ok
}

func recordedSelectorSource(source json.RawMessage, value string) (json.RawMessage, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(source, &fields) != nil || fields == nil || strings.ContainsRune(value, 0) {
		return nil, false
	}
	fields["equalTo"], _ = json.Marshal(value)
	raw, err := json.Marshal(fields)
	return raw, err == nil
}

func (m StringMatcher) RecordingOperand() (*string, bool) {
	if m.valueMatcher != nil {
		return m.valueMatcher.RecordingOperand()
	}
	return m.EqualTo, true
}

// CaptureFieldOperand treats a missing value differently from an empty field.
// For structured fields use the same selectors as for request bodies.
func (m StringMatcher) CaptureFieldOperand(values []string) (StringMatcher, bool) {
	if m.valueMatcher == nil {
		if m.EqualTo == nil || len(values) == 0 || !utf8.ValidString(values[0]) || strings.ContainsRune(values[0], 0) {
			return StringMatcher{}, false
		}
		value := values[0]
		m.EqualTo = &value
		return m, true
	}
	for _, raw := range values {
		resolved, ok := NewRequestBody([]byte(raw), "").CaptureOperand(*m.valueMatcher)
		if !ok {
			continue
		}
		m.valueMatcher = &resolved
		if resolved.jsonPath != nil {
			m.MatchesJSONPath = resolved.jsonPath.source
		}
		if resolved.xmlPath != nil {
			m.MatchesXPath = resolved.xmlPath.source
		}
		return m, true
	}
	return StringMatcher{}, false
}
