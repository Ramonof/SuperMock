package models

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
)

// RecordedBodyMatcher derives a replay rule from the actual payload.
// Recorded strings containing matcher syntax must remain literal.
func RecordedBodyMatcher(body []byte) BodyMatcher {
	if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
		return BodyMatcher{binary: bytes.Clone(body)}
	}
	if json.Valid(body) {
		var value any
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		if decoder.Decode(&value) == nil {
			source, _ := json.Marshal(value)
			if !bytes.Contains(source, []byte("${json-unit.")) && !bytes.Contains(source, []byte("#{json-unit.")) {
				if expected, err := normalizeJSONBody(value, false); err == nil {
					return BodyMatcher{jsonBody: &jsonBodyPattern{source: string(source), expected: expected}}
				}
			}
		}
	}
	source := string(body)
	if bytes.HasPrefix(bytes.TrimSpace(body), []byte("<")) {
		if doc, err := parseXMLDocument(body); err == nil {
			return BodyMatcher{xmlBody: &xmlBodyPattern{options: xmlBodyOptions{Source: source}, expected: xmlNormalization{}.normalize(doc)}}
		}
	}
	return BodyMatcher{text: StringMatcher{EqualTo: &source}}
}
