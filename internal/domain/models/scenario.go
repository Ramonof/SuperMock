package models

import (
	"errors"
	"strings"
)

type ScenarioRule struct {
	Name     string `json:"name"`
	Required string `json:"requiredState,omitempty"`
	Next     string `json:"newState,omitempty"`
}

type ScenarioState struct {
	Name           string   `json:"name"`
	State          string   `json:"state"`
	PossibleStates []string `json:"possibleStates"`
}

var ErrUnknownScenarioState = errors.New("state is not declared by the scenario")

func (s *ScenarioRule) Validate() error {
	if s == nil {
		return nil
	}
	if strings.TrimSpace(s.Name) == "" {
		return errors.New("scenario name is required")
	}
	for _, value := range []string{s.Name, s.Required, s.Next} {
		if strings.ContainsRune(value, 0) || (value != "" && strings.TrimSpace(value) == "") || len(value) > 1024 {
			return errors.New("scenario names and states must contain text and fit within 1024 bytes")
		}
	}
	return nil
}

func (s RestStub) ScenarioRule() *ScenarioRule {
	if s.RequestConditions == nil {
		return nil
	}
	return s.RequestConditions.Scenario
}

func (s RestStub) HasBodyPatterns() bool {
	return (s.RequestConditions != nil && (s.RequestConditions.Mountebank != nil || s.RequestConditions.GraphQLQuery != nil || s.RequestConditions.Expression != nil || s.RequestConditions.OpenAPIRequestError != nil || s.RequestConditions.OpenAPIValidBody != nil)) || s.MatchesRawBody()
}

func (s RestStub) MatchesRawBody() bool {
	c := s.RequestConditions
	return c != nil && (len(c.BodyPatterns) > 0 || len(c.FormParameters)+len(c.FoldedFormParameters) > 0 || len(c.MultipartPatterns) > 0)
}
