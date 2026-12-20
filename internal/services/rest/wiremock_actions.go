package rest

import (
	"bytes"
	"encoding/json"
	"errors"
)

// Cloud documents a name-to-parameters map. WireMock 2 also emitted an
// ordered list, which can contain several callbacks with the same name.
type wirePostServeActions []wireEventListener

func (actions *wirePostServeActions) UnmarshalJSON(raw []byte) error {
	keys := json.NewDecoder(bytes.NewReader(raw))
	keys.UseNumber()
	if !uniquePattern(keys, 0) {
		return errors.New("expected unique postServeActions fields")
	}
	var list []wireEventListener
	switch raw[0] {
	case '{':
		var entries map[string]json.RawMessage
		if err := json.Unmarshal(raw, &entries); err != nil {
			return err
		}
		for name, parameters := range entries {
			list = append(list, wireEventListener{Name: name, Parameters: parameters})
		}
	case '[':
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&list); err != nil {
			return err
		}
	default:
		return errors.New("expected a postServeActions object or array")
	}
	for _, action := range list {
		if action.Name != "webhook" {
			return errors.New("unsupported post serve action")
		}
	}
	*actions = list
	return nil
}
