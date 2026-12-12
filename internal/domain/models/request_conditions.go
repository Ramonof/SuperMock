package models

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"golang.org/x/net/http/httpguts"
)

type StringMatcher struct {
	EqualTo         *string `json:"equalTo,omitempty"`
	CaseInsensitive bool    `json:"caseInsensitive,omitempty"`
	Contains        *string `json:"contains,omitempty"`
	DoesNotContain  *string `json:"doesNotContain,omitempty"`
	Matches         *string `json:"matches,omitempty"`
	DoesNotMatch    *string `json:"doesNotMatch,omitempty"`
	Absent          *bool   `json:"absent,omitempty"`
	pattern         *regexp.Regexp
}

func compileFullValuePattern(expression string) (*regexp.Regexp, error) {
	pattern, err := regexp.Compile(expression)
	if err != nil {
		return nil, err
	}
	// A shorter alternative must not hide a full-value match at the same offset.
	pattern.Longest()
	return pattern, nil
}

func matchesFullValue(pattern *regexp.Regexp, value string) bool {
	span := pattern.FindStringIndex(value)
	return span != nil && span[0] == 0 && span[1] == len(value)
}

func (m *StringMatcher) UnmarshalJSON(data []byte) error {
	type fields StringMatcher
	var parsed fields
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&parsed); err != nil {
		return err
	}
	count := 0
	for _, field := range []bool{parsed.EqualTo != nil, parsed.Contains != nil, parsed.DoesNotContain != nil, parsed.Matches != nil, parsed.DoesNotMatch != nil, parsed.Absent != nil} {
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
	expression := parsed.Matches
	if expression == nil {
		expression = parsed.DoesNotMatch
	}
	if expression != nil {
		pattern, err := compileFullValuePattern("(?s)" + *expression)
		if err != nil {
			return fmt.Errorf("invalid regular expression: %w", err)
		}
		parsed.pattern = pattern
	}
	*m = StringMatcher(parsed)
	return nil
}

func (m StringMatcher) accepts(values []string) bool {
	if m.Absent != nil {
		return len(values) == 0
	}
	for _, value := range values {
		var match bool
		switch {
		case m.EqualTo != nil:
			match = value == *m.EqualTo || (m.CaseInsensitive && strings.EqualFold(value, *m.EqualTo))
		case m.Contains != nil:
			match = strings.Contains(value, *m.Contains)
		case m.DoesNotContain != nil:
			match = !strings.Contains(value, *m.DoesNotContain)
		case m.pattern != nil:
			match = matchesFullValue(m.pattern, value) == (m.Matches != nil)
		}
		if match {
			return true
		}
	}
	return false
}

type RequestConditions struct {
	DataSource   *CSVBinding              `json:"dataSource,omitempty"`
	URL          *URLCondition            `json:"url,omitempty"`
	Scenario     *ScenarioRule            `json:"scenario,omitempty"`
	BodyPatterns []BodyMatcher            `json:"bodyPatterns,omitempty"`
	Headers      map[string]StringMatcher `json:"headers,omitempty"`
	Cookies      map[string]StringMatcher `json:"cookies,omitempty"`
}

func (c *RequestConditions) UnmarshalJSON(data []byte) error {
	type fields RequestConditions
	var parsed fields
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
	normalized.Scenario = parsed.Scenario
	normalized.DataSource = parsed.DataSource
	normalized.URL = parsed.URL
	if normalized.URL != nil && normalized.URL.Matches == ".*" {
		normalized.URL = nil
	}
	*c = normalized
	return nil
}

func NewRequestConditions(headers, cookies map[string]StringMatcher, body []BodyMatcher) (RequestConditions, error) {
	c := RequestConditions{Cookies: cookies, BodyPatterns: body}
	if len(headers) > 0 {
		c.Headers = make(map[string]StringMatcher, len(headers))
	}
	for name, rule := range headers {
		if !httpguts.ValidHeaderFieldName(name) {
			return c, errors.New("invalid header name")
		}
		key := http.CanonicalHeaderKey(name)
		if _, duplicate := c.Headers[key]; duplicate {
			return c, fmt.Errorf("duplicate header condition %q", key)
		}
		c.Headers[key] = rule
	}
	for name := range cookies {
		if !httpguts.ValidHeaderFieldName(name) {
			return c, errors.New("invalid cookie name")
		}
	}
	return c, nil
}

func (c *RequestConditions) Count() int {
	if c == nil {
		return 0
	}
	count := len(c.Headers) + len(c.Cookies) + len(c.BodyPatterns)
	if c.DataSource != nil && !c.DataSource.AllowEmpty {
		count++
	}
	if c.URL != nil {
		count++
	}
	if c.Scenario != nil && c.Scenario.Required != "" {
		count++
	}
	return count
}

func (c *RequestConditions) MatchesHeadersAndCookies(r *http.Request) bool {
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
