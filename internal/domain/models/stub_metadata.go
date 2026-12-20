package models

import (
	"encoding/json"
	"errors"
)

// StubMetadata holds user annotations only. Raw values avoid rounding IDs or
// decimals when converting mappings through the native API.
type StubMetadata map[string]json.RawMessage

func managedMetadataKey(key string) bool {
	switch key {
	case "supermockDataSource", "supermockExpression", "supermockPreferredMedia",
		"supermockOpenAPIValidBody", "supermockOpenAPIRequestError", "supermockStateMatchers",
		"supermockStateOperations", "supermockRewriteOriginHostname":
		return true
	}
	return false
}

func UserMetadata(all map[string]json.RawMessage) StubMetadata {
	var user StubMetadata
	for k, v := range all {
		if !managedMetadataKey(k) {
			if user == nil {
				user = make(StubMetadata)
			}
			user[k] = v
		}
	}
	return user
}

func (m *StubMetadata) UnmarshalJSON(raw []byte) error {
	var user map[string]json.RawMessage
	if err := json.Unmarshal(raw, &user); err != nil {
		return errors.New("metadata must be a JSON object")
	}
	for key := range user {
		if managedMetadataKey(key) {
			return errors.New("metadata cannot override a managed SuperMock field")
		}
	}
	*m = user
	return nil
}

// Matches only considers user annotations. Missing metadata requires an
// explicit absent matcher so negative string tests cannot select untagged stubs.
func (m StubMetadata) Matches(pattern BodyMatcher) (bool, error) {
	if len(m) == 0 {
		return pattern.text.Absent != nil, nil
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return false, err
	}
	return pattern.matches(&bodyMatchInput{body: raw}), nil
}
