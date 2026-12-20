package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/antchfx/xpath"
	"github.com/brianvoe/gofakeit/v7"
	"github.com/ohler55/ojg/jp"
	"golang.org/x/net/http/httpguts"
)

const maxTemplateOutput = 4 << 20

// Values are substituted once, so request data cannot introduce another expression.
var requestExpression = regexp.MustCompile(`^request\.(?:(id|clientIp|method|url|path|scheme|host|port|baseUrl|body|bodyAsBase64)|(path|pathSegments)\.(?:\[([[:alnum:]_.-]+)\]|([[:alnum:]_-]+))|(query|headers|cookies)\.(?:\[([^\[\]]+)\]|([[:alnum:]_-]+))(?:\.(?:\[(-?[0-9]+)\]|(-?[0-9]+|first|last)))?)$`)

type templatePart struct {
	calendar    *calendarTemplate
	literal     string
	field       string
	key         string
	index       int // negative indexes are relative to the end
	raw         bool
	path        jp.Expr
	pathSource  *templatePart
	pathDefault *templatePart
	xmlPath     *xpath.Expr
	loop        *templateLoop
	branches    []conditionalBranch
	properties  []string
	constant    any
	operands    []templatePart
	helper      *templateHelperCall
	collection  bool
	depth       int // lexical distance to a loop variable
}

func (p *templateParser) parseBodyPath(tail, close string, part *templatePart, depth int) (rest string, found bool, err error) {
	for _, name := range []string{"jsonPath", "xPath", "soapXPath"} {
		args, ok := cutTemplateWord(tail, name)
		if !ok {
			continue
		}
		part.field = name
		if name == "jsonPath" {
			source, tail, err := p.operand(args, depth+1)
			if err != nil {
				return "", true, err
			}
			pattern := strings.TrimLeft(tail, " \t\r\n")
			if pattern == tail || len(pattern) == 0 || (pattern[0] != '\'' && pattern[0] != '"') {
				return "", true, errors.New("JSONPath requires a quoted expression")
			}
			expr, rest, err := p.jsonPathArguments(pattern, close, part, depth)
			if err != nil {
				return "", true, err
			}
			if source.field != "body" {
				part.pathSource = &source
			}
			if !strings.HasPrefix(expr, "$") {
				return "", true, errors.New("JSONPath must start with $")
			}
			part.path, err = jp.ParseString(expr)
			return rest, true, err
		}
		expr, rest, err := parseBodyPathArgument(args, close)
		if err != nil {
			return "", true, err
		}
		part.xmlPath, err = xpath.Compile(expr)
		return rest, true, err
	}
	return "", false, nil
}

var csvItemField = regexp.MustCompile(`^data\.items\.([0-9]+)\.(?:\[([^\[\]]+)\]|([[:alnum:]_-]+))$`)

func (part *templatePart) parseTemplateField(expr string) error {
	expr = strings.TrimSpace(expr)
	if expr == "request.pathSegments" {
		part.field = "pathSegments"
		return nil
	}
	if expr == "request.multipart" {
		part.field = "multipart"
		return nil
	}
	if expr == "request.parts" || strings.HasPrefix(expr, "request.parts.") {
		return part.parsePartReference(expr)
	}
	if expr == "previousValue" {
		part.field = expr
		return nil
	}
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
	if expr == "hostname" {
		part.field = "host"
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
		key := match[3] + match[4]
		if strings.Trim(key, "0123456789") != "" {
			part.field, part.key = "pathParameter", key
			return nil
		}
		part.field, idx = "segment", key
	}
	if match[5] != "" {
		part.field = match[5]
		part.key = match[6] + match[7]
		idx = match[8] + match[9]
		part.collection = idx == ""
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

func indexedValue[T any](values []T, index int) (T, bool) {
	if index < 0 {
		index += len(values)
	}
	if index >= 0 && index < len(values) {
		return values[index], true
	}
	var zero T
	return zero, false
}

type requestIdentityKey struct{}

func withRequestIdentity(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), requestIdentityKey{}, gofakeit.UUID()))
}

type requestMetadata struct {
	dataJSON       *templateJSONDocument
	dataBody       *csvRequestBody
	recorded       *models.JournalFields
	missingCapture *bool
	id             string
	request        *http.Request
	path           string
	segments       []string
	pathParameters map[string]string
	query          url.Values
	cookies        map[string][]string
}

// WireMock splits the decoded path and discards empty components.
func requestPathSegments(path string) []string {
	return strings.FieldsFunc(path, func(c rune) bool { return c == '/' })
}

func newRequestMetadata(r *http.Request, path string) requestMetadata {
	cookies := map[string][]string{}
	for _, c := range r.Cookies() {
		cookies[c.Name] = append(cookies[c.Name], c.Value)
	}
	id, ok := r.Context().Value(requestIdentityKey{}).(string)
	if !ok {
		id = gofakeit.UUID()
	}
	return requestMetadata{id: id, request: r, path: path, segments: requestPathSegments(path), query: r.URL.Query(), cookies: cookies}
}

func (m requestMetadata) withStubPath(stub models.RestStub, escapedPath string) requestMetadata {
	if rule := stub.URLCondition(); rule != nil && rule.PathTemplate != nil {
		m.pathParameters = rule.PathTemplate.Values(escapedPath)
	} else if strings.Contains(stub.Path, "{") {
		// Older stubs match a decoded path and ignore leading/trailing slashes.
		segments := strings.Split(strings.Trim(m.path, "/"), "/")
		pattern := strings.Split(strings.Trim(stub.Path, "/"), "/")
		if len(pattern) == len(segments) {
			m.pathParameters = make(map[string]string)
			for i, part := range pattern {
				if len(part) > 2 && part[0] == '{' && part[len(part)-1] == '}' {
					m.pathParameters[part[1:len(part)-1]] = segments[i]
				}
			}
		}
	}
	return m
}

func requestAuthority(r *http.Request) (url.URL, string) {
	scheme, standardPort := "http", "80"
	if r.TLS != nil {
		scheme, standardPort = "https", "443"
	}
	return url.URL{Scheme: scheme, Host: r.Host}, standardPort
}

func effectivePort(authority url.URL, standardPort string) string {
	if port := authority.Port(); port != "" {
		return port
	}
	return standardPort
}

func (m requestMetadata) lookup(part templatePart) (string, bool) {
	switch part.field {
	case "dataJSONPath":
		return m.dataJSONValue(part)
	case "body", "bodyAsBase64":
		if m.dataBody == nil {
			return "", false
		}
		if part.field == "bodyAsBase64" {
			return m.dataBody.encoded, true
		}
		return m.dataBody.text, m.dataBody.validText
	}
	if m.recorded != nil {
		switch part.field {
		case "scheme", "host", "port", "baseUrl", "url":
			value, ok := recordedOriginOrURL(m.recorded, part.field)
			if !ok && m.missingCapture != nil {
				*m.missingCapture = true
			}
			return value, ok
		case "clientIp":
			if m.recorded.ClientIP != "" {
				return m.recorded.ClientIP, true
			}
			if m.missingCapture != nil {
				*m.missingCapture = true
			}
			return "", false
		case "id":
			if m.missingCapture != nil && m.id == "" {
				*m.missingCapture = true
			}
		}
	}
	switch part.field {
	case "scheme", "host", "port", "baseUrl":
		authority, standardPort := requestAuthority(m.request)
		switch part.field {
		case "scheme":
			return authority.Scheme, true
		case "host":
			return authority.Hostname(), authority.Host != ""
		case "port":
			return effectivePort(authority, standardPort), true
		}
		if authority.Host == "" {
			return "", false
		}
		if authority.Port() == standardPort {
			authority.Host = strings.TrimSuffix(authority.Host, ":"+standardPort)
		}
		return authority.String(), true
	case "clientIp":
		ip := models.ClientIP(m.request)
		return ip, ip != ""
	case "id":
		return m.id, m.id != ""
	case "method":
		return m.request.Method, true
	case "url":
		if m.request.URL.RawQuery != "" || m.request.URL.ForceQuery {
			return m.path + "?" + m.request.URL.RawQuery, true
		}
		return m.path, true
	case "path", "pathSegments":
		return m.path, true
	case "pathParameter":
		v, ok := m.pathParameters[part.key]
		return v, ok
	}
	values := m.values(part)
	return indexedValue(values, part.index)
}

func (m requestMetadata) values(part templatePart) []string {
	if m.missingCapture != nil && m.recorded != nil {
		observed := true
		switch part.field {
		case "headers":
			_, observed = m.recorded.Headers[http.CanonicalHeaderKey(part.key)]
		case "query":
			_, observed = m.recorded.Query[part.key]
		case "cookies":
			_, observed = m.recorded.Cookies[part.key]
		}
		if !observed {
			*m.missingCapture = true
		}
	}
	switch part.field {
	case "segment":
		return m.segments
	case "query":
		return m.query[part.key]
	case "headers":
		return m.request.Header.Values(part.key)
	case "cookies":
		return m.cookies[part.key]
	default:
		return nil
	}
}

var errInvalidRenderedHeader = errors.New("template produced an invalid HTTP header")

func renderTemplateResponse(stub *models.RestStub, renderer *templateRenderer) error {
	var headers responseHeaders
	if stub.ResponseHeaders != "" {
		if err := json.Unmarshal([]byte(stub.ResponseHeaders), &headers); err != nil {
			return errors.New("invalid configured headers")
		}
	}
	remaining := 64 << 10
	for name, values := range headers {
		for i, source := range values {
			value, err := renderer.render(source, remaining-len(name))
			if err != nil {
				return err
			}
			if !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) {
				return errInvalidRenderedHeader
			}
			remaining -= len(name) + len(value)
			if remaining < 0 {
				return errors.New("rendered headers exceed size limit")
			}
			values[i] = value
		}
	}
	rendered, err := renderer.render(stub.ResponseBody, maxTemplateOutput)
	if err != nil {
		return err
	}
	if headers != nil {
		data, _ := json.Marshal(headers)
		stub.ResponseHeaders = string(data)
	}
	stub.ResponseBody, stub.Type = rendered, "text"
	return nil
}

func writeTemplateError(w http.ResponseWriter, err error) {
	if errors.Is(err, errStaleState) {
		http.Error(w, errStaleState.Error(), http.StatusConflict)
		return
	}
	if errors.Is(err, errInvalidRenderedHeader) {
		http.Error(w, err.Error(), 400)
		return
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "request body exceeds 1 MiB", 413)
		return
	}
	http.Error(w, "failed to render configured template", 500)
}

func validateHeaderTemplates(source string, variables map[string]boundVariable) error {
	if source == "" {
		return nil
	}
	var headers responseHeaders
	if err := json.Unmarshal([]byte(source), &headers); err != nil {
		return err
	}
	for key, values := range headers {
		if strings.Contains(key, "{{") || !httpguts.ValidHeaderFieldName(key) {
			return errors.New("template header names must be literal HTTP field names")
		}
		for _, value := range values {
			if _, err := compileTemplate(value, false, variables); err != nil {
				return fmt.Errorf("header %s: %w", key, err)
			}
		}
	}
	return nil
}
