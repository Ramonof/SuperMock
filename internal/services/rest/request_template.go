package rest

import (
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
)

const maxTemplateOutput = 4 << 20

// Accept request-model expressions only. Values are substituted once, so
// delimiters in request data cannot introduce another expression.
var requestExpression = regexp.MustCompile(`^request\.(?:(method|url|path|body|bodyAsBase64)|(path)\.\[([0-9]+)\]|(query|headers|cookies)\.(?:\[([^\[\]]+)\]|([[:alnum:]_-]+))(?:\.(?:\[([0-9]+)\]|([0-9]+|first|last)))?)$`)

type templatePart struct {
	literal string
	field   string
	key     string
	index   int // -1 selects the last value
	raw     bool
}

func parseRequestTemplate(source string) ([]templatePart, error) {
	if len(source) > maxTemplateOutput {
		return nil, errors.New("response template exceeds 4 MiB")
	}
	var parts []templatePart
	for source != "" {
		literal, tail, found := strings.Cut(source, "{{")
		if !found {
			parts = append(parts, templatePart{literal: literal})
			break
		}
		raw := strings.HasPrefix(tail, "{")
		close := "}}"
		if raw {
			tail = tail[1:]
			close = "}}}"
		}
		expr, rest, closed := strings.Cut(tail, close)
		if !closed {
			return nil, errors.New("unclosed template expression")
		}
		match := requestExpression.FindStringSubmatch(strings.TrimSpace(expr))
		if match == nil {
			return nil, fmt.Errorf("unsupported request expression %.120q", expr)
		}
		part := templatePart{literal: literal, field: match[1], raw: raw}
		idx := ""
		if match[2] != "" {
			part.field = "segment"
			idx = match[3]
		}
		if match[4] != "" {
			part.field = match[4]
			part.key = match[5] + match[6]
			idx = match[7] + match[8]
		}
		switch idx {
		case "", "first":
		case "last":
			part.index = -1
		default:
			n, err := strconv.Atoi(idx)
			if err != nil {
				return nil, errors.New("invalid request value index")
			}
			part.index = n
		}
		parts = append(parts, part)
		if len(parts) > 4096 {
			return nil, errors.New("too many template substitutions")
		}
		source = rest
	}
	return parts, nil
}

func templateValueAt(values []string, index int) string {
	if index == -1 {
		index = len(values) - 1
	}
	if index < 0 || index >= len(values) {
		return ""
	}
	return values[index]
}

func (service *Rest) serveRequestTemplate(w http.ResponseWriter, r *http.Request, stub models.RestStub, path string) {
	parts, err := parseRequestTemplate(stub.ResponseBody)
	if err != nil {
		http.Error(w, "invalid configured response template", 500)
		return
	}
	segments := strings.Split(strings.TrimPrefix(path, "/"), "/")
	query := r.URL.Query()
	cookies := map[string][]string{}
	for _, c := range r.Cookies() {
		cookies[c.Name] = append(cookies[c.Name], c.Value)
	}
	var body, encoded string
	var bodyRead bool
	var out strings.Builder
	for _, part := range parts {
		var value string
		switch part.field {
		case "method":
			value = r.Method
		case "url":
			value = path
			if r.URL.RawQuery != "" || r.URL.ForceQuery {
				value += "?" + r.URL.RawQuery
			}
		case "path":
			value = path
		case "segment":
			value = templateValueAt(segments, part.index)
		case "query":
			value = templateValueAt(query[part.key], part.index)
		case "headers":
			value = templateValueAt(r.Header.Values(part.key), part.index)
		case "cookies":
			value = templateValueAt(cookies[part.key], part.index)
		case "body", "bodyAsBase64":
			if !bodyRead {
				data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
				if err != nil {
					var tooLarge *http.MaxBytesError
					if errors.As(err, &tooLarge) {
						http.Error(w, "request body exceeds 1 MiB", 413)
					} else {
						http.Error(w, "cannot read request body", 400)
					}
					return
				}
				body = string(data)
				bodyRead = true
			}
			value = body
			if part.field == "bodyAsBase64" {
				if encoded == "" {
					encoded = base64.StdEncoding.EncodeToString([]byte(body))
				}
				value = encoded
			}
		}
		if !part.raw {
			value = html.EscapeString(value)
		}
		if out.Len()+len(part.literal)+len(value) > maxTemplateOutput {
			http.Error(w, "rendered response exceeds 4 MiB", 500)
			return
		}
		out.WriteString(part.literal)
		out.WriteString(value)
	}
	service.writeStubResponse(w, stub, []byte(out.String()), "text/plain; charset=utf-8")
}
