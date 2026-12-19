package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"io"

	"SuperStub/internal/recording"
	"SuperStub/internal/services/rest"
	"gopkg.in/yaml.v3"
)

type duplicatePolicy = recording.Policy

const (
	createScenarios     = recording.CreateScenarios
	createNewDuplicates = recording.CreateNew
	ignoreDuplicates    = recording.Ignore
	overwriteDuplicates = recording.Overwrite
)

func importConfigFlag(flags *flag.FlagSet, policy *duplicatePolicy, rules **rest.RecordingRules) {
	flags.Func("import-config-file", "YAML request transformations and duplicate policy for bundles or HTTP projects", func(path string) error {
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
		if !config.Import.Policy.Valid() {
			return errors.New("expected import.duplicatePolicy: ignore, overwrite, create_new or create_scenarios")
		}
		*policy = config.Import.Policy
		return nil
	})
}
