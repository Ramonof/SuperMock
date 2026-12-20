package models

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"SuperStub/internal/graphql"
	"SuperStub/internal/mountebank"
	"SuperStub/internal/openapimatch"
	"SuperStub/internal/wireregex"

	"golang.org/x/net/http/httpguts"
)

type StringMatcher struct {
	MatchesJSONPath json.RawMessage `json:"matchesJsonPath,omitempty"`
	MatchesXPath    json.RawMessage `json:"matchesXPath,omitempty"`
	XPathNamespaces json.RawMessage `json:"xPathNamespaces,omitempty"`
	valueMatcher    *BodyMatcher
	NumberConditions
	DateAdjustment
	Before          *string `json:"before,omitempty"`
	After           *string `json:"after,omitempty"`
	EqualToDateTime *string `json:"equalToDateTime,omitempty"`
	ActualFormat    string  `json:"actualFormat,omitempty"`
	ActualLocale    string  `json:"actualLocale,omitempty"`
	date            *dateComparison
	EqualTo         *string         `json:"equalTo,omitempty"`
	CaseInsensitive bool            `json:"caseInsensitive,omitempty"`
	Contains        *string         `json:"contains,omitempty"`
	DoesNotContain  *string         `json:"doesNotContain,omitempty"`
	Matches         *string         `json:"matches,omitempty"`
	DoesNotMatch    *string         `json:"doesNotMatch,omitempty"`
	Absent          *bool           `json:"absent,omitempty"`
	HasExactly      []StringMatcher `json:"hasExactly,omitempty"`
	Includes        []StringMatcher `json:"includes,omitempty"`
	And             []StringMatcher `json:"and,omitempty"`
	Or              []StringMatcher `json:"or,omitempty"`
	Not             *StringMatcher  `json:"not,omitempty"`
	pattern         *wireregex.FullPattern
}

// Nested text predicates may contain logical operators. Track their
// input across the entire tree so no branch can recursively re-enter XPath.
type stringMatcherSource uint8

const (
	requestFieldValue stringMatcherSource = iota
	jsonPathValue
	xmlPathValue
)

func (m StringMatcher) MarshalJSON() ([]byte, error) {
	if m.valueMatcher != nil && m.MatchesJSONPath == nil && m.MatchesXPath == nil {
		return m.valueMatcher.MarshalJSON()
	}
	type fields StringMatcher
	return json.Marshal(fields(m))
}

func (m *StringMatcher) UnmarshalJSON(data []byte) error {
	remaining := 256
	return m.decode(data, 0, &remaining, requestFieldValue)
}

func (m *StringMatcher) decode(data []byte, depth int, remaining *int, source stringMatcherSource) error {
	if depth > 16 || *remaining == 0 {
		return errors.New("string matcher exceeds nesting or size limit")
	}
	*remaining--
	if source == requestFieldValue {
		// Delegate complete equality predicates to the body matcher. Its
		// strict decoder also rejects conflicting operators and options.
		var keys map[string]json.RawMessage
		if err := json.Unmarshal(data, &keys); err != nil {
			return err
		}
		if keys["equalToJson"] != nil || keys["equalToXml"] != nil || keys["binaryEqualTo"] != nil {
			var value BodyMatcher
			if err := json.Unmarshal(data, &value); err != nil {
				return err
			}
			*m = StringMatcher{valueMatcher: &value}
			return nil
		}
	}
	type fields StringMatcher
	var wire struct {
		fields
		HasExactly json.RawMessage `json:"hasExactly"`
		Includes   json.RawMessage `json:"includes"`
		And        json.RawMessage `json:"and"`
		Or         json.RawMessage `json:"or"`
		Not        json.RawMessage `json:"not"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&wire); err != nil {
		return err
	}
	parsed := wire.fields
	date, err := compileDate(parsed.Before, parsed.After, parsed.EqualToDateTime, parsed.ActualFormat, parsed.ActualLocale, parsed.DateAdjustment)
	if err != nil {
		return err
	}
	parsed.date = date
	count := 0
	if date != nil {
		count++
	}
	if parsed.MatchesJSONPath != nil {
		if source == jsonPathValue {
			return errors.New("nested JSONPath matchers are not supported")
		}
		path, err := newJSONPathPattern(parsed.MatchesJSONPath)
		if err != nil {
			return err
		}
		parsed.valueMatcher = &BodyMatcher{jsonPath: path}
		count++
	}
	if parsed.MatchesXPath != nil {
		if source != requestFieldValue {
			return errors.New("nested XPath matchers are not supported")
		}
		options := map[string]json.RawMessage{"matchesXPath": parsed.MatchesXPath}
		if parsed.XPathNamespaces != nil {
			options["xPathNamespaces"] = parsed.XPathNamespaces
		}
		path, err := newXMLPathPattern(options)
		if err != nil {
			return err
		}
		parsed.valueMatcher = &BodyMatcher{xmlPath: path}
		count++
	} else if parsed.XPathNamespaces != nil {
		return errors.New("xPathNamespaces requires matchesXPath")
	}
	count += parsed.NumberConditions.count()
	for _, field := range []bool{parsed.EqualTo != nil, parsed.Contains != nil, parsed.DoesNotContain != nil, parsed.Matches != nil, parsed.DoesNotMatch != nil, parsed.Absent != nil, wire.And != nil, wire.Or != nil, wire.Not != nil, wire.HasExactly != nil, wire.Includes != nil} {
		if field {
			count++
		}
	}
	if count != 1 {
		return errors.New("supply exactly one string matcher")
	}
	if parsed.CaseInsensitive && parsed.EqualTo == nil {
		return errors.New("caseInsensitive requires equalTo")
	}
	if parsed.Absent != nil && !*parsed.Absent {
		return errors.New("absent must be true")
	}
	if wire.Not != nil {
		parsed.Not = &StringMatcher{}
		if err := parsed.Not.decode(wire.Not, depth+1, remaining, source); err != nil {
			return err
		}
	}
	if wire.And != nil || wire.Or != nil || wire.HasExactly != nil || wire.Includes != nil {
		raw := wire.And
		dest := &parsed.And
		minimum := 2
		switch {
		case wire.Or != nil:
			raw, dest = wire.Or, &parsed.Or
		case wire.HasExactly != nil:
			raw, dest, minimum = wire.HasExactly, &parsed.HasExactly, 1
		case wire.Includes != nil:
			raw, dest, minimum = wire.Includes, &parsed.Includes, 1
		}
		if minimum == 1 && depth != 0 {
			return errors.New("multi-value matcher must be outermost")
		}
		var parts []json.RawMessage
		if json.Unmarshal(raw, &parts) != nil || len(parts) < minimum || len(parts) > *remaining {
			return fmt.Errorf("matcher requires at least %d children within the size limit", minimum)
		}
		*dest = make([]StringMatcher, len(parts))
		for i := range parts {
			if err := (*dest)[i].decode(parts[i], depth+1, remaining, source); err != nil {
				return err
			}
		}
	}
	expression := parsed.Matches
	if expression == nil {
		expression = parsed.DoesNotMatch
	}
	if expression != nil {
		pattern, err := wireregex.CompileFull("(?s)" + *expression)
		if err != nil {
			return fmt.Errorf("invalid regular expression: %w", err)
		}
		parsed.pattern = pattern
	}
	*m = StringMatcher(parsed)
	return nil
}

func (m StringMatcher) accepts(values []string) bool {
	if m.HasExactly != nil {
		return len(values) == len(m.HasExactly) && matchDistinctValues(m.HasExactly, values)
	}
	if m.Includes != nil {
		return matchDistinctValues(m.Includes, values)
	}
	if len(values) == 0 {
		return m.acceptsValue("", false, false)
	}
	for _, value := range values {
		if m.acceptsValue(value, true, false) {
			return true
		}
	}
	return false
}

func (m StringMatcher) acceptsValue(value string, present, body bool) bool {
	switch {
	case m.HasExactly != nil || m.Includes != nil:
		return present && m.accepts([]string{value})
	case m.Not != nil:
		return !m.Not.acceptsValue(value, present, body)
	case m.And != nil:
		for _, child := range m.And {
			if !child.acceptsValue(value, present, body) {
				return false
			}
		}
		return true
	case m.Or != nil:
		for _, child := range m.Or {
			if child.acceptsValue(value, present, body) {
				return true
			}
		}
		return false
	case m.Absent != nil:
		return !present
	case !present && !body:
		return false
	case m.valueMatcher != nil:
		return m.valueMatcher.matches(&bodyMatchInput{body: []byte(value)})
	case m.date != nil:
		return m.date.matches(value)
	case m.NumberConditions.count() != 0:
		return m.NumberConditions.matches(value)
	case m.EqualTo != nil:
		return value == *m.EqualTo || (m.CaseInsensitive && strings.EqualFold(value, *m.EqualTo))
	case m.Contains != nil:
		return strings.Contains(value, *m.Contains)
	case m.DoesNotContain != nil:
		return !strings.Contains(value, *m.DoesNotContain)
	case m.pattern != nil:
		return m.pattern.MatchString(value) == (m.Matches != nil)
	}
	return false
}

type RequestConditions struct {
	ClientIP              *StringMatcher           `json:"clientIp,omitempty"`
	MountebankCORS        bool                     `json:"mountebankAllowCORS,omitempty"`
	RecordedBodyFile      bool                     `json:"recordedBodyFile,omitempty"`
	Metadata              StubMetadata             `json:"metadata,omitempty"`
	PreferredMedia        *PreferredMedia          `json:"preferredMedia,omitempty"`
	OpenAPIValidBody      *openapimatch.Rule       `json:"openAPIValidBody,omitempty"`
	OpenAPIRequestError   *openapimatch.Rule       `json:"openAPIRequestError,omitempty"`
	Mountebank            *mountebank.Predicates   `json:"mountebankPredicates,omitempty"`
	Expression            *string                  `json:"expression,omitempty"`
	Webhooks              []Webhook                `json:"webhooks,omitempty"`
	BasicAuthCredentials  *BasicAuthCredentials    `json:"basicAuthCredentials,omitempty"`
	StateMatchers         []StateMatcher           `json:"stateMatchers,omitempty"`
	StateOperations       []StateOperation         `json:"stateOperations,omitempty"`
	GraphQLQuery          *graphql.Matcher         `json:"graphqlQuery,omitempty"`
	DataSource            *CSVBinding              `json:"dataSource,omitempty"`
	URL                   *URLCondition            `json:"url,omitempty"`
	Scenario              *ScenarioRule            `json:"scenario,omitempty"`
	BodyPatterns          []BodyMatcher            `json:"bodyPatterns,omitempty"`
	Headers               map[string]StringMatcher `json:"headers,omitempty"`
	Cookies               map[string]StringMatcher `json:"cookies,omitempty"`
	QueryParameters       map[string]StringMatcher `json:"queryParameters,omitempty"`
	FormParameters        map[string]StringMatcher `json:"formParameters,omitempty"`
	MultipartPatterns     []MultipartPattern       `json:"multipartPatterns,omitempty"`
	FoldedQueryParameters map[string]StringMatcher `json:"foldedQueryParameters,omitempty"`
	FoldedFormParameters  map[string]StringMatcher `json:"foldedFormParameters,omitempty"`
}

func (c *RequestConditions) UnmarshalJSON(data []byte) error {
	type fields RequestConditions
	var parsed struct {
		fields
		Credentials json.RawMessage `json:"basicAuthCredentials"`
		Peer        json.RawMessage `json:"clientIp"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&parsed); err != nil {
		return err
	}
	normalized, err := NewRequestConditions(parsed.Headers, parsed.Cookies, parsed.BodyPatterns)
	if err != nil {
		return err
	}
	if err := parsed.Scenario.Validate(); err != nil {
		return err
	}
	normalized.ClientIP, err = ParseClientIPMatcher(parsed.Peer)
	if err != nil {
		return err
	}
	normalized.BasicAuthCredentials, err = ParseBasicAuthCredentials(parsed.Credentials)
	if err != nil {
		return err
	}
	if err := parsed.PreferredMedia.Validate(); err != nil {
		return err
	}
	normalized.Metadata = parsed.Metadata
	normalized.RecordedBodyFile = parsed.RecordedBodyFile
	normalized.PreferredMedia = parsed.PreferredMedia
	normalized.OpenAPIRequestError = parsed.OpenAPIRequestError
	normalized.OpenAPIValidBody = parsed.OpenAPIValidBody
	normalized.Mountebank = parsed.Mountebank
	normalized.MountebankCORS = parsed.MountebankCORS
	normalized.Expression = parsed.Expression
	normalized.StateMatchers = parsed.StateMatchers
	normalized.StateOperations = parsed.StateOperations
	normalized.Webhooks = parsed.Webhooks
	normalized.Scenario = parsed.Scenario
	normalized.GraphQLQuery = parsed.GraphQLQuery
	normalized.DataSource = parsed.DataSource
	normalized.URL = parsed.URL
	normalized.QueryParameters = parsed.QueryParameters
	normalized.FormParameters = parsed.FormParameters
	normalized.MultipartPatterns = parsed.MultipartPatterns
	normalized.FoldedQueryParameters = parsed.FoldedQueryParameters
	normalized.FoldedFormParameters = parsed.FoldedFormParameters
	if normalized.URL != nil && normalized.URL.Matches == ".*" {
		normalized.URL = nil
	}
	*c = normalized
	return nil
}

func NewRequestConditions(headers, cookies map[string]StringMatcher, body []BodyMatcher) (RequestConditions, error) {
	c := RequestConditions{Cookies: cookies, BodyPatterns: body}
	var err error
	c.Headers, err = canonicalMatcherHeaders(headers)
	if err != nil {
		return c, err
	}
	for name := range cookies {
		if !httpguts.ValidHeaderFieldName(name) {
			return c, errors.New("invalid cookie name")
		}
	}
	return c, nil
}

func canonicalMatcherHeaders(headers map[string]StringMatcher) (map[string]StringMatcher, error) {
	var normalized map[string]StringMatcher
	if len(headers) > 0 {
		normalized = make(map[string]StringMatcher, len(headers))
	}
	for name, rule := range headers {
		if !httpguts.ValidHeaderFieldName(name) {
			return nil, errors.New("invalid header name")
		}
		key := http.CanonicalHeaderKey(name)
		if _, duplicate := normalized[key]; duplicate {
			return nil, fmt.Errorf("duplicate header condition %q", key)
		}
		normalized[key] = rule
	}
	return normalized, nil
}

func (c *RequestConditions) Count() int {
	if c == nil {
		return 0
	}
	count := len(c.StateMatchers) + len(c.Headers) + len(c.Cookies) + len(c.BodyPatterns) + len(c.QueryParameters) + len(c.FormParameters) + len(c.MultipartPatterns)
	count += len(c.FoldedQueryParameters) + len(c.FoldedFormParameters)
	if c.PreferredMedia != nil {
		count++
	}
	if c.OpenAPIValidBody != nil {
		count++
	}
	if c.OpenAPIRequestError != nil {
		count++
	}
	if c.Mountebank != nil {
		count++
	}
	if c.Expression != nil {
		count++
	}
	if c.ClientIP != nil {
		count++
	}
	if c.BasicAuthCredentials != nil {
		count++
	}
	if c.GraphQLQuery != nil {
		count++
	}
	if c.DataSource != nil && !c.DataSource.AllowEmpty {
		count++
	}
	if c.URL != nil {
		if c.URL.PathTemplate != nil {
			count += len(c.URL.PathTemplate.Parameters)
		} else {
			count++
		}
	}
	if c.Scenario != nil && c.Scenario.Required != "" {
		count++
	}
	return count
}

func (c *RequestConditions) MatchesRequestFields(r *http.Request) bool {
	return c.checkRequestFields(r, nil)
}

// MismatchedRequestFields reports field names without retaining request values.
func (c *RequestConditions) MismatchedRequestFields(r *http.Request) []string {
	var differences []string
	c.checkRequestFields(r, &differences)
	return differences
}

func (c *RequestConditions) checkRequestFields(r *http.Request, differences *[]string) bool {
	if c == nil {
		return true
	}
	if p := c.PreferredMedia; p != nil && SelectPreferredMedia(p.Available, strings.Join(r.Header.Values("Accept"), ",")) != p.Selected {
		if differences == nil {
			return false
		}
		*differences = append(*differences, "header Accept")
	}
	if c.ClientIP != nil {
		ip := ClientIP(r)
		if !c.ClientIP.acceptsValue(ip, ip != "", false) {
			if differences == nil {
				return false
			}
			*differences = append(*differences, "clientIp")
		}
	}
	if c.BasicAuthCredentials != nil && !c.BasicAuthCredentials.MatchesRequest(r) {
		if differences == nil {
			return false
		}
		*differences = append(*differences, "basic authentication")
	}
	if len(c.QueryParameters)+len(c.FoldedQueryParameters) > 0 {
		query := r.URL.Query()
		for name, matcher := range c.FoldedQueryParameters {
			if !matcher.accepts(valuesWithFoldedName(query, name)) {
				if differences == nil {
					return false
				}
				*differences = append(*differences, "query "+name)
			}
		}
		for name, matcher := range c.QueryParameters {
			if !matcher.accepts(query[name]) {
				if differences == nil {
					return false
				}
				*differences = append(*differences, "query "+name)
			}
		}
	}
	for name, matcher := range c.Headers {
		values := r.Header.Values(name)
		if name == "Host" && r.Host != "" {
			values = []string{r.Host}
		}
		if !matcher.accepts(values) {
			if differences == nil {
				return false
			}
			*differences = append(*differences, "header "+name)
		}
	}
	if len(c.Cookies) > 0 {
		values := map[string][]string{}
		for _, cookie := range r.Cookies() {
			values[cookie.Name] = append(values[cookie.Name], cookie.Value)
		}
		for name, matcher := range c.Cookies {
			if !matcher.accepts(values[name]) {
				if differences == nil {
					return false
				}
				*differences = append(*differences, "cookie "+name)
			}
		}
	}
	return differences == nil || len(*differences) == 0
}

func (c RequestConditions) Value() (driver.Value, error) {
	data, err := json.Marshal(c)
	return string(data), err
}

func (c *RequestConditions) Scan(value any) error {
	switch data := value.(type) {
	case []byte:
		return json.Unmarshal(data, c)
	case string:
		return json.Unmarshal([]byte(data), c)
	default:
		return fmt.Errorf("unexpected request conditions type %T", value)
	}
}
