package models

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
)

// RecordingOperand exposes only the literal right-hand side of an equality
// matcher. Selectors that return lists cannot identify a single source value.
func (m BodyMatcher) RecordingOperand() (operand *string, singular bool) {
	if p := m.jsonPath; p != nil && p.value != nil {
		return p.value.text.EqualTo, p.expr.Normal()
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
	var spec map[string]json.RawMessage
	if json.Unmarshal(m.jsonPath.source, &spec) != nil {
		return BodyMatcher{}, false
	}
	spec["equalTo"], _ = json.Marshal(value)
	raw, err := json.Marshal(spec)
	if err != nil {
		return BodyMatcher{}, false
	}
	path, err := newJSONPathPattern(raw)
	if err != nil {
		return BodyMatcher{}, false
	}
	return BodyMatcher{jsonPath: path}, true
}
