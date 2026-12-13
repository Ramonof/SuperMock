package rest

import (
	"bytes"
	"encoding/base64"
	"errors"
	"maps"
	"mime"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
)

func (p *templatePart) parsePartReference(expr string) error {
	p.field = "parts"
	if expr == "request.parts" {
		return nil
	}
	props, err := parseJSONProperties(strings.TrimPrefix(expr, "request.parts."))
	if err != nil || len(props) == 0 || len(props) > 4 {
		return errors.New("invalid multipart property")
	}
	for _, prop := range props {
		if prop == "" {
			return errors.New("empty multipart property")
		}
	}
	if len(props) >= 2 {
		switch props[1] {
		case "body", "bodyAsBase64", "binary":
			if len(props) != 2 {
				return errors.New("unexpected multipart body property")
			}
		case "headers":
			if len(props) >= 3 {
				props[2] = textproto.CanonicalMIMEHeaderKey(props[2])
			}
			if len(props) == 4 && props[3] != "first" && props[3] != "last" {
				if _, err := strconv.ParseUint(props[3], 10, 31); err != nil {
					return errors.New("invalid multipart header index")
				}
			}
		default:
			return errors.New("unknown multipart part property")
		}
	}
	p.properties = props
	return nil
}

func (r *templateRenderer) multipartBoundary() string {
	if r.request.request == nil {
		return ""
	}
	media, params, err := mime.ParseMediaType(r.request.request.Header.Get("Content-Type"))
	if err != nil || !strings.HasPrefix(media, "multipart/") {
		return ""
	}
	return params["boundary"]
}

func partIsBinary(media string, data []byte) bool {
	if media == "" {
		return !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0
	}
	if strings.HasPrefix(media, "text/") || strings.HasSuffix(media, "+json") || strings.HasSuffix(media, "+xml") {
		return false
	}
	switch media {
	case "application/json", "application/xml", "application/javascript", "application/x-www-form-urlencoded":
		return false
	}
	return true
}

func partModel(part models.RequestPart) *templateJSONObject {
	headers := &templateJSONObject{fields: make(map[string]any, len(part.Headers)), mimeHeaders: true}
	for _, name := range slices.Sorted(maps.Keys(part.Headers)) {
		values := part.Headers[name]
		if len(values) == 1 {
			headers.SetValueForKey(name, values[0])
			continue
		}
		items := make([]any, len(values))
		for i, v := range values {
			items[i] = v
		}
		headers.SetValueForKey(name, items)
	}
	data := part.Body()
	media, params, _ := mime.ParseMediaType(part.Headers.Get("Content-Type"))
	content := data
	if charset := params["charset"]; charset != "" {
		if codec, err := urlCharset(charset); err == nil && codec != nil {
			if decoded, err := codec.NewDecoder().Bytes(data); err == nil {
				content = decoded
			}
		}
	}
	result := &templateJSONObject{fields: make(map[string]any, 4)}
	result.SetValueForKey("binary", partIsBinary(media, data))
	result.SetValueForKey("headers", headers)
	result.SetValueForKey("body", strings.ToValidUTF8(string(content), "\uFFFD"))
	result.SetValueForKey("bodyAsBase64", base64.StdEncoding.EncodeToString(data))
	return result
}

func (r *templateRenderer) partReference(p templatePart) (any, error) {
	if r.multipartParts == nil {
		parts := &templateJSONObject{fields: make(map[string]any)}
		if boundary := r.multipartBoundary(); boundary != "" {
			if err := r.loadBody(); err != nil {
				return nil, err
			}
			for _, part := range models.ParseRequestParts([]byte(r.body), boundary) {
				if part.Name != "" {
					parts.SetValueForKey(part.Name, partModel(part))
				}
			}
		}
		r.multipartParts = parts
	}
	props := p.properties
	if len(props) < 3 {
		return jsonPropertyValue(r.multipartParts, props), nil
	}
	value := jsonPropertyValue(r.multipartParts, props[:3])
	values, multiple := value.([]any)
	index := 0
	if len(props) == 4 {
		switch props[3] {
		case "first":
		case "last":
			if multiple {
				index = len(values) - 1
			}
		default:
			index, _ = strconv.Atoi(props[3])
		}
	}
	if multiple && index >= 0 && index < len(values) {
		return values[index], nil
	}
	if !multiple && index == 0 {
		return value, nil
	}
	return nil, nil
}
