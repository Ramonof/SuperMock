package rest

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/antchfx/xpath"
	"github.com/ohler55/ojg/jp"
	"golang.org/x/net/http/httpguts"
)

const maxTemplateOutput = 4 << 20

// Values are substituted once, so request data cannot introduce another expression.
var requestExpression = regexp.MustCompile(`^request\.(?:(method|url|path|scheme|host|port|baseUrl|body|bodyAsBase64)|(path)\.\[([0-9]+)\]|(query|headers|cookies)\.(?:\[([^\[\]]+)\]|([[:alnum:]_-]+))(?:\.(?:\[([0-9]+)\]|([0-9]+|first|last)))?)$`)

type templatePart struct {
	literal string
	field   string
	key     string
	index   int // -1 selects the last value
	raw     bool
	path    jp.Expr
	xmlPath *xpath.Expr
}

func parseBodyPath(tail, close string, part *templatePart) (rest string, found bool, err error) {
	for _, name := range []string{"jsonPath", "xPath", "soapXPath"} {
		args, ok := cutTemplateWord(tail, name)
		if !ok {
			continue
		}
		expr, rest, err := parseBodyPathArgument(args, close)
		if err != nil {
			return "", true, err
		}
		part.field = name
		if name == "jsonPath" {
			if !strings.HasPrefix(expr, "$") {
				return "", true, errors.New("JSONPath must start with $")
			}
			part.path, err = jp.ParseString(expr)
		} else {
			part.xmlPath, err = xpath.Compile(expr)
		}
		return rest, true, err
	}
	return "", false, nil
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
		part := templatePart{literal: literal, raw: raw}
		if rest, ok, err := parseBodyPath(tail, close, &part); ok {
			if err != nil {
				return nil, err
			}
			source = rest
		} else {
			expr, rest, closed := strings.Cut(tail, close)
			if !closed {
				return nil, errors.New("unclosed template expression")
			}
			if err := part.parseTemplateField(expr); err != nil {
				return nil, err
			}
			source = rest
		}
		parts = append(parts, part)
		if len(parts) > 4096 {
			return nil, errors.New("too many template substitutions")
		}
	}
	return parts, nil
}

var csvItemField = regexp.MustCompile(`^data\.items\.([0-9]+)\.(?:\[([^\[\]]+)\]|([[:alnum:]_-]+))$`)

func (part *templatePart) parseTemplateField(expr string) error {
	expr = strings.TrimSpace(expr)
	if expr == "data.items" {
		part.field = "csvRows"
		return nil
	}
	if match := csvItemField.FindStringSubmatch(expr); match != nil {
		var err error
		part.index, err = strconv.Atoi(match[1])
		if err != nil {
			return errors.New("invalid CSV row index")
		}
		part.field, part.key = "csvCell", match[2]+match[3]
		return nil
	}
	return part.parseRequestField(expr)
}

func (part *templatePart) parseRequestField(expr string) error {
	match := requestExpression.FindStringSubmatch(strings.TrimSpace(expr))
	if match == nil {
		return fmt.Errorf("unsupported request expression %.120q", expr)
	}
	part.field = match[1]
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
			return errors.New("invalid request value index")
		}
		part.index = n
	}
	return nil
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

type requestMetadata struct {
	request  *http.Request
	path     string
	segments []string
	query    url.Values
	cookies  map[string][]string
}

func newRequestMetadata(r *http.Request, path string) requestMetadata {
	cookies := map[string][]string{}
	for _, c := range r.Cookies() {
		cookies[c.Name] = append(cookies[c.Name], c.Value)
	}
	return requestMetadata{request: r, path: path, segments: strings.Split(strings.TrimPrefix(path, "/"), "/"), query: r.URL.Query(), cookies: cookies}
}

func (m requestMetadata) lookup(part templatePart) (string, bool) {
	var values []string
	switch part.field {
	case "scheme", "host", "port", "baseUrl":
		scheme, standardPort := "http", "80"
		if m.request.TLS != nil {
			scheme, standardPort = "https", "443"
		}
		authority := url.URL{Scheme: scheme, Host: m.request.Host}
		switch part.field {
		case "scheme":
			return scheme, true
		case "host":
			return authority.Hostname(), authority.Host != ""
		case "port":
			if port := authority.Port(); port != "" {
				return port, true
			}
			return standardPort, true
		}
		if authority.Host == "" {
			return "", false
		}
		if authority.Port() == standardPort {
			authority.Host = strings.TrimSuffix(authority.Host, ":"+standardPort)
		}
		return authority.String(), true
	case "method":
		return m.request.Method, true
	case "url":
		if m.request.URL.RawQuery != "" || m.request.URL.ForceQuery {
			return m.path + "?" + m.request.URL.RawQuery, true
		}
		return m.path, true
	case "path":
		return m.path, true
	case "segment":
		values = m.segments
	case "query":
		values = m.query[part.key]
	case "headers":
		values = m.request.Header.Values(part.key)
	case "cookies":
		values = m.cookies[part.key]
	default:
		return "", false
	}
	return templateValueAt(values, part.index), len(values) > 0 && part.index < len(values)
}

func (service *Rest) serveRequestTemplate(w http.ResponseWriter, r *http.Request, stub models.RestStub, path string, rows models.CSVTable) {
	meta := newRequestMetadata(r, path)
	var body, encoded string
	var bodyRead bool
	var document templateJSONDocument
	var xmlDoc models.XMLTemplateDocument
	render := func(source string, limit int) (string, error) {
		parts, err := parseRequestTemplate(source)
		if err != nil {
			return "", err
		}
		var out strings.Builder
		for _, part := range parts {
			var value string
			switch part.field {
			case "csvRows", "csvCell":
				value, err = csvTemplateValue(rows, part, limit-out.Len()-len(part.literal))
				if err != nil {
					return "", err
				}
			case "body", "bodyAsBase64", "jsonPath", "xPath", "soapXPath":
				if !bodyRead {
					data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
					if err != nil {
						return "", err
					}
					body = string(data)
					bodyRead = true
				}
				value = body
				switch part.field {
				case "xPath", "soapXPath":
					value, err = xmlDoc.Select(body, part.xmlPath, part.field == "soapXPath", limit-out.Len()-len(part.literal))
					if err != nil {
						return "", err
					}
				case "jsonPath":
					value, err = document.selectValue(body, part.path, limit-out.Len()-len(part.literal))
					if err != nil {
						return "", err
					}
				case "bodyAsBase64":
					if encoded == "" {
						encoded = base64.StdEncoding.EncodeToString([]byte(body))
					}
					value = encoded
				}
			default:
				value, _ = meta.lookup(part)
			}
			if !part.raw {
				value = html.EscapeString(value)
			}
			if out.Len()+len(part.literal)+len(value) > limit {
				return "", errors.New("rendered template exceeds size limit")
			}
			out.WriteString(part.literal)
			out.WriteString(value)
		}
		return out.String(), nil
	}
	var headers map[string]string
	if stub.ResponseHeaders != "" {
		if err := json.Unmarshal([]byte(stub.ResponseHeaders), &headers); err != nil {
			http.Error(w, "invalid configured headers", 500)
			return
		}
	}
	remaining := 64 << 10
	for name, source := range headers {
		value, err := render(source, remaining-len(name))
		if err != nil {
			writeTemplateError(w, err)
			return
		}
		if !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) {
			http.Error(w, "template produced an invalid HTTP header", 400)
			return
		}
		remaining -= len(name) + len(value)
		if remaining < 0 {
			http.Error(w, "rendered headers exceed size limit", 500)
			return
		}
		headers[name] = value
	}
	rendered, err := render(stub.ResponseBody, maxTemplateOutput)
	if err != nil {
		writeTemplateError(w, err)
		return
	}
	if headers != nil {
		data, _ := json.Marshal(headers)
		stub.ResponseHeaders = string(data)
	}
	service.writeStubResponse(w, r, stub, []byte(rendered), "text/plain; charset=utf-8")
}

func writeTemplateError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "request body exceeds 1 MiB", 413)
		return
	}
	http.Error(w, "failed to render configured template", 500)
}

func validateHeaderTemplates(source string) error {
	if source == "" {
		return nil
	}
	var headers map[string]string
	if err := json.Unmarshal([]byte(source), &headers); err != nil {
		return err
	}
	for key, value := range headers {
		if strings.Contains(key, "{{") || !httpguts.ValidHeaderFieldName(key) {
			return errors.New("template header names must be literal HTTP field names")
		}
		if _, err := parseRequestTemplate(value); err != nil {
			return fmt.Errorf("header %s: %w", key, err)
		}
	}
	return nil
}
