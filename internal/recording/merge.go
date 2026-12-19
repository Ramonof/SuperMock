// Package recording applies recording policies to WireMock mappings.
package recording

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

type Policy string

const (
	CreateScenarios Policy = "create_scenarios"
	CreateNew       Policy = "create_new"
	Ignore          Policy = "ignore"
	Overwrite       Policy = "overwrite"
)

func (p Policy) Valid() bool {
	switch p {
	case Ignore, Overwrite, CreateNew, CreateScenarios:
		return true
	}
	return false
}

// Compare the serialized request pattern, independently of object field order,
// display names, IDs and responses. Do not round numbers in JSON matchers.
func recordedPattern(raw json.RawMessage) (string, error) {
	var mapping struct {
		Request map[string]any `json:"request"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&mapping); err != nil {
		return "", err
	}
	if mapping.Request == nil {
		return "", nil
	}
	key, err := json.Marshal(mapping.Request)
	return string(key), err
}

type Bundle struct {
	Mappings []json.RawMessage `json:"mappings"`
}

// Merge mutates a private snapshot and returns the indexes to persist.
// Discard the snapshot if planning or persisting the changes fails.
func (bundle *Bundle) Merge(group []json.RawMessage, policy Policy, session string) (map[int]bool, error) {
	if !policy.Valid() {
		return nil, errors.New("unknown duplicate policy")
	}
	if policy == CreateScenarios {
		if session == "" {
			return nil, errors.New("missing recording session")
		}
		return bundle.addScenarios(group, session)
	}
	if policy == CreateNew {
		return bundle.addNew(group)
	}
	names := map[string]bool{}
	routes := map[string]int{}
	changed := map[int]bool{}
	for i, raw := range bundle.Mappings {
		var item struct {
			Name         string
			ScenarioName string
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		names[item.Name] = true
		key, err := recordedPattern(raw)
		if err != nil {
			return nil, err
		}
		if key != "" && item.ScenarioName == "" {
			if _, found := routes[key]; found {
				routes[key] = -1
			} else {
				routes[key] = i
			}
		}
	}
	for _, raw := range group {
		var entry struct {
			Name     string
			Response json.RawMessage
		}
		if err := json.Unmarshal(raw, &entry); err != nil || entry.Name == "" {
			return nil, errors.New("missing recorded mapping name")
		}
		key, err := recordedPattern(raw)
		if err != nil {
			return nil, err
		}
		if index, found := routes[key]; found {
			if policy != Overwrite {
				continue
			}
			if index < 0 {
				return nil, errors.New("cannot overwrite ambiguous request pattern")
			}
			var old map[string]json.RawMessage
			if err = json.Unmarshal(bundle.Mappings[index], &old); err != nil {
				return nil, err
			}
			if len(entry.Response) == 0 {
				return nil, errors.New("missing recorded response")
			}
			// Updating the response retains the stub's identity, annotations,
			// priority and any service-specific extensions.
			old["response"] = entry.Response
			bundle.Mappings[index], err = json.Marshal(old)
			if err != nil {
				return nil, err
			}
			changed[index] = true
			continue
		}
		if names[entry.Name] {
			if policy == Overwrite {
				return nil, fmt.Errorf("name %q belongs to another request pattern", entry.Name)
			}
			continue
		}
		names[entry.Name] = true
		index := len(bundle.Mappings)
		if key != "" {
			routes[key] = index
		}
		changed[index] = true
		bundle.Mappings = append(bundle.Mappings, raw)
	}
	return changed, nil
}
