package models

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// PathTemplate compares decoded values within the original URL segment boundaries.
type PathTemplate struct {
	Template   string                   `json:"template"`
	Parameters map[string]StringMatcher `json:"parameters,omitempty"`
	segments   []pathTemplateSegment
}
type pathTemplateSegment struct {
	literal string
	pattern *regexp.Regexp
	names   []string
}

var pathVariable = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)

func NewPathTemplateURL(template string, parameters map[string]StringMatcher) (*URLCondition, error) {
	if !strings.HasPrefix(template, "/") || strings.ContainsAny(template, "?# \t\n\r\x00") || !utf8.ValidString(template) {
		return nil, errors.New("expected an absolute path template without a query or fragment")
	}
	t := &PathTemplate{Template: template, Parameters: parameters}
	names := make(map[string]bool)
	for _, part := range strings.Split(template[1:], "/") {
		var segment pathTemplateSegment
		var expression strings.Builder
		expression.WriteString("^(?s:")
		for {
			literal, tail, found := strings.Cut(part, "{")
			decoded, err := url.PathUnescape(literal)
			if err != nil || strings.Contains(literal, "}") {
				return nil, errors.New("invalid literal in path template")
			}
			segment.literal = decoded
			expression.WriteString(regexp.QuoteMeta(decoded))
			if !found {
				break
			}
			name, rest, closed := strings.Cut(tail, "}")
			if !closed || !pathVariable.MatchString(name) || names[name] {
				return nil, fmt.Errorf("invalid or repeated path variable %q", name)
			}
			names[name] = true
			segment.names = append(segment.names, name)
			expression.WriteString("(.+?)")
			part = rest
		}
		if len(segment.names) > 0 {
			expression.WriteString(")$")
			pattern, err := regexp.Compile(expression.String())
			if err != nil {
				return nil, err
			}
			segment.pattern = pattern
		}
		t.segments = append(t.segments, segment)
	}
	for name := range parameters {
		if !names[name] {
			return nil, fmt.Errorf("path parameter %q is missing from template", name)
		}
	}
	return &URLCondition{PathTemplate: t}, nil
}

// Values resolves the path variables using the same boundaries as routing.
func (t *PathTemplate) Values(path string) map[string]string {
	out := make(map[string]string)
	if !t.match(path, out) {
		return nil
	}
	return out
}

func (t *PathTemplate) match(path string, out map[string]string) bool {
	rest, ok := strings.CutPrefix(path, "/")
	if !ok {
		return false
	}
	for i, segment := range t.segments {
		raw, next, more := strings.Cut(rest, "/")
		if more != (i+1 < len(t.segments)) {
			return false
		}
		value, err := url.PathUnescape(raw)
		if err != nil {
			return false
		}
		if segment.pattern == nil {
			if value != segment.literal {
				return false
			}
		} else {
			matches := segment.pattern.FindStringSubmatch(value)
			if matches == nil {
				return false
			}
			for j, name := range segment.names {
				if out != nil {
					out[name] = matches[j+1]
					continue
				}
				if rule, ok := t.Parameters[name]; ok && !rule.accepts([]string{matches[j+1]}) {
					return false
				}
			}
		}
		rest = next
	}
	return len(t.segments) > 0
}

func (t *PathTemplate) LiteralSegments() int {
	count := 0
	for _, segment := range t.segments {
		if segment.pattern == nil && segment.literal != "" {
			count++
		}
	}
	return count
}
