package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"SuperStub/internal/wireregex"
)

type URLCondition struct {
	PathTemplate *PathTemplate `json:"pathTemplate,omitempty"`
	EqualTo      string        `json:"equalTo,omitempty"`
	Matches      string        `json:"matches,omitempty"`
	PathMatches  string        `json:"pathMatches,omitempty"`
	pattern      *wireregex.FullPattern
}

func (c *URLCondition) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if len(fields) != 1 {
		return errors.New("expected a single URL condition")
	}
	for mode, raw := range fields {
		if mode == "pathTemplate" {
			var spec PathTemplate
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&spec); err != nil {
				return err
			}
			parsed, err := NewPathTemplateURL(spec.Template, spec.Parameters)
			if err != nil {
				return err
			}
			*c = *parsed
			return nil
		}
		var target string
		if json.Unmarshal(raw, &target) != nil || target == "" {
			return errors.New("expected a nonempty URL matcher")
		}
		var value *URLCondition
		var err error
		switch mode {
		case "equalTo":
			value, err = NewExactURL(target)
		case "matches", "pathMatches":
			value, err = NewURLPattern(target, mode == "pathMatches")
		default:
			return errors.New("unknown URL condition")
		}
		if err != nil {
			return err
		}
		*c = *value
	}
	return nil
}

func NewURLPattern(expression string, pathOnly bool) (*URLCondition, error) {
	if expression == "" {
		return nil, errors.New("URL pattern must not be empty")
	}
	re, err := wireregex.CompileFull(expression)
	if err != nil {
		return nil, err
	}
	rule := &URLCondition{pattern: re}
	if pathOnly {
		rule.PathMatches = expression
	} else {
		rule.Matches = expression
	}
	return rule, nil
}

func (c *URLCondition) Accepts(path, full string) bool {
	if c.PathTemplate != nil {
		return c.PathTemplate.match(path, nil)
	}
	if c.EqualTo != "" {
		return c.EqualTo == full
	}
	if c.pattern == nil {
		return false
	}
	value := full
	if c.PathMatches != "" {
		value = path
	}
	return c.pattern.MatchString(value)
}

func NewExactURL(target string) (*URLCondition, error) {
	if !strings.HasPrefix(target, "/") || strings.ContainsAny(target, "# \t\r\n") {
		return nil, errors.New("expected a project-relative URL starting with / and without a fragment or spaces")
	}
	if _, err := url.ParseRequestURI(target); err != nil {
		return nil, err
	}
	return &URLCondition{EqualTo: target}, nil
}

func (s RestStub) URLCondition() *URLCondition {
	if s.RequestConditions == nil {
		return nil
	}
	return s.RequestConditions.URL
}
