package models

import (
	"mime"
	"net/url"
	"strings"
)

// RequestBody shares decoded representations across candidate stubs on one request.
type RequestBody struct {
	input       bodyMatchInput
	mediaType   string
	formParsed  bool
	form        url.Values
	formErr     error
	boundary    string
	partsParsed bool
	parts       []RequestPart
}

func NewRequestBody(data []byte, contentType string) *RequestBody {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = ""
	}
	return &RequestBody{input: bodyMatchInput{body: data}, mediaType: mediaType, boundary: params["boundary"]}
}

func (b *RequestBody) parseForm() bool {
	if b.mediaType != "application/x-www-form-urlencoded" {
		return false
	}
	if !b.formParsed {
		b.form, b.formErr = url.ParseQuery(string(b.input.body))
		b.formParsed = true
	}
	return b.formErr == nil
}

// FormValues reads only the encoded request body, never query parameters.
func (b *RequestBody) FormValues(name string) []string {
	if !b.parseForm() {
		return nil
	}
	return b.form[name]
}

func (b *RequestBody) Matches(c *RequestConditions) bool {
	if len(c.FormParameters)+len(c.FoldedFormParameters) > 0 {
		if !b.parseForm() {
			return false
		}
		for name, matcher := range c.FormParameters {
			if !matcher.accepts(b.form[name]) {
				return false
			}
		}
		for name, matcher := range c.FoldedFormParameters {
			if !matcher.accepts(valuesWithFoldedName(b.form, name)) {
				return false
			}
		}
	}
	if len(c.MultipartPatterns) != 0 {
		if !strings.HasPrefix(b.mediaType, "multipart/") || b.boundary == "" {
			return false
		}
		if !b.partsParsed {
			b.parts = ParseRequestParts(b.input.body, b.boundary)
			b.partsParsed = true
		}
		for _, rule := range c.MultipartPatterns {
			if !rule.matches(b.parts) {
				return false
			}
		}
	}
	return b.input.matchesAll(c.BodyPatterns)
}

func valuesWithFoldedName(fields url.Values, name string) []string {
	var result []string
	for key, values := range fields {
		if strings.EqualFold(key, name) {
			result = append(result, values...)
		}
	}
	return result
}
