package models

import (
	"mime"
	"net/url"
)

// RequestBody shares decoded representations across candidate stubs on one request.
type RequestBody struct {
	input      bodyMatchInput
	mediaType  string
	formParsed bool
	form       url.Values
	formErr    error
}

func NewRequestBody(data []byte, contentType string) *RequestBody {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = ""
	}
	return &RequestBody{input: bodyMatchInput{body: data}, mediaType: mediaType}
}

func (b *RequestBody) Matches(c *RequestConditions) bool {
	if len(c.FormParameters) > 0 {
		if b.mediaType != "application/x-www-form-urlencoded" {
			return false
		}
		if !b.formParsed {
			b.form, b.formErr = url.ParseQuery(string(b.input.body))
			b.formParsed = true
		}
		if b.formErr != nil {
			return false
		}
		for name, matcher := range c.FormParameters {
			if !matcher.accepts(b.form[name]) {
				return false
			}
		}
	}
	return b.input.matchesAll(c.BodyPatterns)
}
