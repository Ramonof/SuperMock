package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Edit only the service nodes involved in sync. Preserve comments, settings
// and the original file if a recorder or editor changed it in the meantime.
type syncManifestEdit struct {
	path     string
	original []byte
	doc      yaml.Node
	services *yaml.Node
}

func newSyncEdit(path string, original []byte, api string) (*syncManifestEdit, error) {
	e := &syncManifestEdit{path: path, original: original}
	if original == nil {
		var err error
		original, err = yaml.Marshal(struct {
			API      string         `yaml:"api,omitempty"`
			Services map[string]any `yaml:"services"`
		}{API: api})
		if err != nil {
			return nil, err
		}
	}
	if err := yaml.Unmarshal(original, &e.doc); err != nil {
		return nil, err
	}
	if len(e.doc.Content) != 1 {
		return nil, errors.New("expected one service manifest")
	}
	e.services = mappingValue(e.doc.Content[0], "services")
	if e.services == nil || e.services.Kind != yaml.MappingNode || e.services.Anchor != "" || mappingValue(e.services, "<<") != nil {
		return nil, errors.New("expected an explicit services mapping")
	}
	return e, nil
}

func (e *syncManifestEdit) unchanged() error {
	current, err := readSyncFile(e.path, 4<<20)
	if e.original == nil && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !bytes.Equal(current, e.original) {
		return errors.New("service manifest changed during synchronization")
	}
	return nil
}

func (e *syncManifestEdit) lock() (func(), error) {
	if err := os.MkdirAll(filepath.Dir(e.path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(e.path+".lock", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, fmt.Errorf("lock service manifest: %w", err)
	}
	unlock := func() { os.Remove(f.Name()) }
	if err = f.Close(); err == nil {
		err = e.unchanged()
	}
	if err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}

func (e *syncManifestEdit) save() error {
	if err := e.unchanged(); err != nil {
		return err
	}
	data, err := yaml.Marshal(&e.doc)
	if err != nil {
		return err
	}
	if len(data) > 4<<20 {
		return errors.New("service manifest exceeds 4 MiB")
	}
	if err = (pullFile{e.path, data}).publish(e.original != nil); err != nil {
		return err
	}
	e.original = data
	return nil
}

func yamlString(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
}
