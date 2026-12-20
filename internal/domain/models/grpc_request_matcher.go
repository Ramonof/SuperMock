package models

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"errors"
)

// GrpcRequestMatcher uses the JSON representation of the incoming protobuf message.
type GrpcRequestMatcher struct {
	rule    BodyMatcher
	literal bool
}

func (m *GrpcRequestMatcher) UnmarshalJSON(data []byte) error {
	var input map[string]json.RawMessage
	if err := json.Unmarshal(data, &input); err != nil {
		return err
	}
	if raw, ok := input["literalJson"]; ok {
		if len(input) != 1 {
			return errors.New("literalJson requires a single matcher")
		}
		var source string
		if err := json.Unmarshal(raw, &source); err != nil {
			return errors.New("literalJson requires a string containing JSON")
		}
		recorded, err := NewRecordedGrpcMatcher([]byte(source))
		if err != nil {
			return err
		}
		*m = *recorded
		return nil
	}
	var rule BodyMatcher
	if err := json.Unmarshal(data, &rule); err != nil {
		return err
	}
	if rule.jsonBody == nil && rule.jsonPath == nil && rule.jsonSchema == nil {
		return errors.New("gRPC request_matcher requires equalToJson, matchesJsonPath or matchesJsonSchema")
	}
	if rule.jsonBody != nil {
		// Stable equality rules for both object input and string-encoded JSON.
		canonical, err := canonicalGrpcJSON([]byte(rule.jsonBody.source))
		if err != nil {
			return err
		}
		rule.jsonBody.source = string(canonical)
	}
	if schema := rule.jsonSchema; schema != nil {
		// The database uses the serialized matcher to detect duplicate rules.
		raw, err := schema.decodedSource()
		if err != nil {
			return err
		}
		schema.Source, err = canonicalGrpcJSON(raw)
		if err != nil {
			return err
		}
		if schema.Version == "" {
			schema.Version = "V202012"
		}
	}
	*m = GrpcRequestMatcher{rule: rule}
	return nil
}

func canonicalGrpcJSON(data []byte) ([]byte, error) {
	if !json.Valid(data) {
		return nil, errors.New("expected JSON message")
	}
	var document any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&document); err != nil {
		return nil, err
	}
	return json.Marshal(document)
}

func NewRecordedGrpcMatcher(data []byte) (*GrpcRequestMatcher, error) {
	canonical, err := canonicalGrpcJSON(data)
	if err != nil {
		return nil, err
	}
	expected, err := parseJSONBody(canonical, false)
	if err != nil {
		return nil, err
	}
	source := string(canonical)
	literal := bytes.Contains(canonical, []byte("${json-unit.")) || bytes.Contains(canonical, []byte("#{json-unit."))
	return &GrpcRequestMatcher{rule: BodyMatcher{jsonBody: &jsonBodyPattern{source: source, expected: expected}}, literal: literal}, nil
}

func (m GrpcRequestMatcher) MarshalJSON() ([]byte, error) {
	if m.literal {
		return json.Marshal(map[string]string{"literalJson": m.rule.jsonBody.source})
	}
	return json.Marshal(m.rule)
}
func (m GrpcRequestMatcher) Value() (driver.Value, error) {
	data, err := m.MarshalJSON()
	return string(data), err
}
func (m *GrpcRequestMatcher) Scan(src any) error {
	switch v := src.(type) {
	case []byte:
		return m.UnmarshalJSON(v)
	case string:
		return m.UnmarshalJSON([]byte(v))
	default:
		return errors.New("expected a stored gRPC JSON matcher")
	}
}

func (m *GrpcRequestMatcher) Matches(body *RequestBody) bool { return m.rule.matches(&body.input) }
