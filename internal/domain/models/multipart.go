package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/textproto"
)

type MultipartPattern struct {
	Name         *string                  `json:"name,omitempty"`
	MatchingType string                   `json:"matchingType,omitempty"`
	Headers      map[string]StringMatcher `json:"headers,omitempty"`
	BodyPatterns []BodyMatcher            `json:"bodyPatterns,omitempty"`
}

func (p *MultipartPattern) UnmarshalJSON(data []byte) error {
	type fields MultipartPattern
	var value *fields
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&value); err != nil {
		return err
	}
	if value == nil {
		return errors.New("multipart pattern must be an object")
	}
	switch value.MatchingType {
	case "", "ANY", "ALL":
	default:
		return errors.New("multipart matchingType must be ANY or ALL")
	}
	headers, err := canonicalMatcherHeaders(value.Headers)
	if err != nil {
		return err
	}
	value.Headers = headers
	*p = MultipartPattern(*value)
	return nil
}

// RequestPart exposes the original MIME headers and bytes used by body matchers.
type RequestPart struct {
	Name    string
	Headers textproto.MIMEHeader
	input   bodyMatchInput
}

func (p RequestPart) Body() []byte { return p.input.body }

func ParseRequestParts(body []byte, boundary string) []RequestPart {
	reader := multipart.NewReader(bytes.NewReader(body), boundary)
	var parts []RequestPart
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			return parts
		}
		if err != nil || len(parts) >= 1000 {
			return nil
		}
		data, err := io.ReadAll(part)
		if err != nil {
			return nil
		}
		parts = append(parts, RequestPart{Name: part.FormName(), Headers: part.Header, input: bodyMatchInput{body: data}})
	}
}

func (p MultipartPattern) matches(parts []RequestPart) bool {
	if len(parts) == 0 {
		return false
	}
	all := p.MatchingType == "ALL"
	for i := range parts {
		match := p.matchesPart(&parts[i])
		if all && !match {
			return false
		}
		if !all && match {
			return true
		}
	}
	return all
}

func (p MultipartPattern) matchesPart(part *RequestPart) bool {
	if p.Name != nil && part.Name != *p.Name {
		return false
	}
	for name, matcher := range p.Headers {
		if !matcher.accepts(part.Headers.Values(name)) {
			return false
		}
	}
	return part.input.matchesAll(p.BodyPatterns)
}
