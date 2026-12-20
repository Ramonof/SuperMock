package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	"SuperStub/internal/domain/models"
)

type wireState struct {
	Name       string `json:"name"`
	Parameters struct {
		Requirements []map[string]json.RawMessage `json:"requirements"`
	} `json:"parameters"`
}

func isWireState(raw json.RawMessage) bool {
	var matcher struct {
		Name string `json:"name"`
	}
	return json.Unmarshal(raw, &matcher) == nil && matcher.Name == "require-state"
}

func literalStateKeys(rules []models.StateMatcher) bool {
	for _, rule := range rules {
		if rule.Key == "" || strings.Contains(rule.Key, "{{") || len(rule.Key) > 1024 || !validStateText(rule.Key) {
			return false
		}
	}
	return true
}

// Cloud places the predicate alongside key and context, while native rules
// nest it under matcher. Preserve JSON numbers and nested patterns verbatim.
func decodeWireState(raw json.RawMessage) ([]models.StateMatcher, error) {
	var m wireState
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	keys := json.NewDecoder(bytes.NewReader(raw))
	keys.UseNumber()
	if !uniquePattern(keys, 0) || dec.Decode(&m) != nil || m.Name != "require-state" || len(m.Parameters.Requirements) == 0 || len(m.Parameters.Requirements) > 100 {
		return nil, errors.New("require-state needs 1 to 100 requirements")
	}
	var rules []models.StateMatcher
	for _, fields := range m.Parameters.Requirements {
		var rule models.StateMatcher
		if json.Unmarshal(fields["key"], &rule.Key) != nil {
			return nil, errors.New("state requirement needs a literal key")
		}
		delete(fields, "key")
		if value, ok := fields["context"]; ok {
			var name *string
			if json.Unmarshal(value, &name) != nil || name == nil || !validStateText(*name) {
				return nil, errors.New("invalid state context")
			}
			rule.Context = *name
			delete(fields, "context")
		}
		pattern, err := json.Marshal(fields)
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(pattern, &rule.Matcher); err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	if !literalStateKeys(rules) {
		return nil, errors.New("require-state keys must be nonempty literal strings up to 1024 bytes")
	}
	return rules, validateStateMatchers(rules)
}

func encodeWireState(rules []models.StateMatcher) (json.RawMessage, error) {
	m := wireState{Name: "require-state"}
	for _, rule := range rules {
		raw, err := json.Marshal(rule.Matcher)
		if err != nil {
			return nil, err
		}
		var fields map[string]json.RawMessage
		if err = json.Unmarshal(raw, &fields); err != nil {
			return nil, err
		}
		fields["key"], _ = json.Marshal(rule.Key)
		if rule.Context != "" {
			fields["context"], _ = json.Marshal(rule.Context)
		}
		m.Parameters.Requirements = append(m.Parameters.Requirements, fields)
	}
	return json.Marshal(m)
}
