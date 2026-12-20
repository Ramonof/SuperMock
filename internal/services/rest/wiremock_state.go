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

type wireChanges struct {
	Operations []map[string]*string `json:"operations"`
}

func encodeWireChanges(ops []models.StateOperation) (json.RawMessage, error) {
	var changes wireChanges
	for _, op := range ops {
		fields := map[string]*string{}
		if op.Operation == "SET_VARIABLE" {
			op.Operation = "REQUEST_VAR"
		} else {
			fields["context"] = &op.Context
		}
		fields["operation"] = &op.Operation
		if op.Operation != "DELETE_CONTEXT" {
			fields["key"] = &op.Key
		}
		if op.Value != nil {
			fields["value"] = op.Value
		}
		changes.Operations = append(changes.Operations, fields)
	}
	return json.Marshal(changes)
}

func decodeWireChanges(raw json.RawMessage) ([]models.StateOperation, error) {
	var changes wireChanges
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if !uniquePattern(json.NewDecoder(bytes.NewReader(raw)), 0) || dec.Decode(&changes) != nil || len(changes.Operations) == 0 || len(changes.Operations) > 100 {
		return nil, errors.New("change-state requires 1 to 100 operations")
	}
	var ops []models.StateOperation
	for _, fields := range changes.Operations {
		// Require an explicit context even for DELETE_CONTEXT. Missing or
		// misspelled fields must never turn a scoped delete into a default one.
		if fields["operation"] == nil {
			return nil, errors.New("missing state operation")
		}
		op := models.StateOperation{Operation: *fields["operation"]}
		expected := 1
		switch op.Operation {
		case "REQUEST_VAR":
			op.Operation = "SET_VARIABLE"
		case "SET", "DELETE", "DELETE_CONTEXT":
			if fields["context"] == nil {
				return nil, errors.New("state change requires a context")
			}
			op.Context = *fields["context"]
			expected++
		default:
			return nil, errors.New("unknown change-state operation")
		}
		if op.Operation != "DELETE_CONTEXT" {
			if fields["key"] == nil {
				return nil, errors.New("state change requires a key")
			}
			op.Key = *fields["key"]
			expected++
		}
		if op.Operation == "SET" || op.Operation == "SET_VARIABLE" {
			if fields["value"] == nil {
				return nil, errors.New("state change requires a value")
			}
			op.Value = fields["value"]
			expected++
		}
		if len(fields) != expected {
			return nil, errors.New("unexpected state operation field")
		}
		ops = append(ops, op)
	}
	return ops, nil
}
