package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"SuperStub/internal/services/rest"
	"gopkg.in/yaml.v3"
)

type duplicatePolicy string

const (
	createScenarios     duplicatePolicy = "create_scenarios"
	createNewDuplicates duplicatePolicy = "create_new"
	ignoreDuplicates    duplicatePolicy = "ignore"
	overwriteDuplicates duplicatePolicy = "overwrite"
)

func importConfigFlag(flags *flag.FlagSet, policy *duplicatePolicy, rules **rest.RecordingRules) {
	flags.Func("import-config-file", "YAML request transformations and local duplicate policy", func(path string) error {
		if *policy != "" || *rules != nil || path == "" {
			return errors.New("expected one import configuration file")
		}
		var config struct {
			Import struct {
				Policy duplicatePolicy  `yaml:"duplicatePolicy"`
				Rules  []map[string]any `yaml:"stubTemplateTransformationRules"`
			} `yaml:"import"`
		}
		raw, err := readSyncFile(path, 1<<20)
		if err != nil {
			return err
		}
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		dec.KnownFields(true)
		if err = dec.Decode(&config); err != nil {
			return err
		}
		if dec.Decode(new(any)) != io.EOF {
			return errors.New("expected one import configuration document")
		}
		if config.Import.Rules != nil {
			data, err := json.Marshal(config.Import.Rules)
			if err != nil {
				return err
			}
			*rules, err = rest.CompileRecordingRules(data)
			if err != nil {
				return err
			}
			if config.Import.Policy == "" {
				return nil
			}
		}
		switch config.Import.Policy {
		case ignoreDuplicates, overwriteDuplicates, createNewDuplicates, createScenarios:
			*policy = config.Import.Policy
			return nil
		default:
			return errors.New("expected import.duplicatePolicy: ignore, overwrite, create_new or create_scenarios")
		}
	})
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

type recordedBundle struct {
	Mappings []json.RawMessage `json:"mappings"`
}

func (bundle *recordedBundle) merge(group []json.RawMessage, policy duplicatePolicy) (map[int]bool, error) {
	if policy == createNewDuplicates {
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
			if policy != overwriteDuplicates {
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
			if policy == overwriteDuplicates {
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
