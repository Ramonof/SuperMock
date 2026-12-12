package models

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"errors"
)

// GrpcRequestMatcher uses the JSON representation of the incoming protobuf message.
type GrpcRequestMatcher struct {
	rule BodyMatcher
}

func (m *GrpcRequestMatcher) UnmarshalJSON(data []byte) error {
	var rule BodyMatcher
	if err := json.Unmarshal(data, &rule); err != nil {
		return err
	}
	if rule.jsonBody == nil && rule.jsonPath == nil {
		return errors.New("gRPC request_matcher requires equalToJson or matchesJsonPath")
	}
	if rule.jsonBody != nil {
		// Stable equality rules for both object input and string-encoded JSON.
		var document any
		decoder := json.NewDecoder(bytes.NewBufferString(rule.jsonBody.source))
		decoder.UseNumber()
		if err := decoder.Decode(&document); err != nil {
			return err
		}
		canonical, err := json.Marshal(document)
		if err != nil {
			return err
		}
		rule.jsonBody.source = string(canonical)
	}
	m.rule = rule
	return nil
}

func (m GrpcRequestMatcher) MarshalJSON() ([]byte, error) { return json.Marshal(m.rule) }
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
