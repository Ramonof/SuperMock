package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Options belong to the invocation directory, independently of the manifest
// selected by --config or --wiremock-dir. Do not log YAML diagnostics: they
// can include literal values from private configuration.
func commandValues(names ...string) (map[string]yaml.Node, error) {
	path := os.Getenv("WMC_VALUES_CONFIG_FILE")
	optional := path == ""
	if optional {
		path = filepath.Join(".wiremock", "config.yaml")
	}
	data, err := readSyncFile(path, 1<<20)
	if err != nil {
		if optional && errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("cannot read WMC_VALUES_CONFIG_FILE: %w", err)
	}
	var fields map[string]yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if dec.Decode(&fields) != nil || fields == nil || dec.Decode(new(yaml.Node)) != io.EOF {
		return nil, errors.New("expected one YAML values mapping in WMC_VALUES_CONFIG_FILE")
	}
	for _, name := range names {
		section, ok := fields[name]
		if !ok {
			return nil, nil
		}
		fields = nil
		if section.Kind != yaml.MappingNode || section.Decode(&fields) != nil {
			return nil, fmt.Errorf("invalid values section %s in WMC_VALUES_CONFIG_FILE", name)
		}
	}
	return fields, nil
}
