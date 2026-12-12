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

type requestPart struct {
	name    string
	headers textproto.MIMEHeader
	input   bodyMatchInput
}

func parseRequestParts(body []byte, boundary string) []requestPart {
	reader := multipart.NewReader(bytes.NewReader(body), boundary)
	var parts []requestPart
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
		parts = append(parts, requestPart{name: part.FormName(), headers: part.Header, input: bodyMatchInput{body: data}})
	}
}

func (p MultipartPattern) matches(parts []requestPart) bool {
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

func (p MultipartPattern) matchesPart(part *requestPart) bool {
	if p.Name != nil && part.name != *p.Name {
		return false
	}
	for name, matcher := range p.Headers {
		if !matcher.accepts(part.headers.Values(name)) {
			return false
		}
	}
	return part.input.matchesAll(p.BodyPatterns)
}
