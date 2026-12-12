package models

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

type URLCondition struct {
	EqualTo string `json:"equalTo,omitempty"`
}

func (c *URLCondition) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	var target string
	if raw, ok := fields["equalTo"]; !ok || len(fields) != 1 || json.Unmarshal(raw, &target) != nil {
		return errors.New("expected a single URL condition")
	}
	value, err := NewExactURL(target)
	if err == nil {
		*c = *value
	}
	return err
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
