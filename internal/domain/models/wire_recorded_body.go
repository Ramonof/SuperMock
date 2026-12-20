package models

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// RecordingBodyPattern applies only to WireMock recording specs. Local
// recorders retain their exact JSON defaults and content sniffing.
type RecordingBodyPattern struct {
	Matcher         string `json:"matcher,omitempty"`
	IgnoreOrder     *bool  `json:"ignoreArrayOrder,omitempty"`
	IgnoreExtra     *bool  `json:"ignoreExtraElements,omitempty"`
	CaseInsensitive *bool  `json:"caseInsensitive,omitempty"`
}

func (p RecordingBodyPattern) Valid() bool {
	switch p.Matcher {
	case "", "auto":
		return true
	case "equalTo":
		return p.IgnoreExtra == nil && p.IgnoreOrder == nil
	case "equalToJson":
		return p.CaseInsensitive == nil
	case "equalToXml":
		return p.IgnoreOrder == nil && p.IgnoreExtra == nil && p.CaseInsensitive == nil
	default:
		return false
	}
}

func (p RecordingBodyPattern) Capture(body []byte, contentType string) BodyMatcher {
	if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
		return RecordedBodyMatcher(body)
	}
	kind := p.Matcher
	if kind == "" || kind == "auto" {
		media, _, _ := strings.Cut(strings.ToLower(contentType), ";")
		switch {
		case strings.Contains(media, "json"):
			kind = "equalToJson"
		case strings.Contains(media, "xml"):
			kind = "equalToXml"
		default:
			kind = "equalTo"
		}
	}
	if kind != "equalTo" {
		// Keep malformed documents and literal JsonUnit markers as plain text.
		m := RecordedBodyMatcher(body)
		if kind == "equalToJson" && m.jsonBody != nil {
			m.jsonBody.ignoreOrder = p.IgnoreOrder == nil || *p.IgnoreOrder
			m.jsonBody.ignoreExtra = p.IgnoreExtra == nil || *p.IgnoreExtra
			return m
		}
		if kind == "equalToXml" && m.xmlBody != nil {
			return m
		}
	}
	source := string(body)
	return BodyMatcher{text: StringMatcher{EqualTo: &source, CaseInsensitive: kind == "equalTo" && p.CaseInsensitive != nil && *p.CaseInsensitive}}
}
