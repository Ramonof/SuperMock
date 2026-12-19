package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"SuperStub/internal/storage"
	"gopkg.in/yaml.v3"
)

const bundleLimit = 20 << 20

// Keep comments and scalar types in an existing YAML document. Reject
// unexpected document shapes before making any changes to the service file.
func localBundleDocument(data []byte) (*yaml.Node, *yaml.Node, map[string]bool, error) {
	if _, err := parseMappingBundle(data, true); err != nil {
		return nil, nil, nil, err
	}
	var doc yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&doc); err != nil {
		return nil, nil, nil, fmt.Errorf("invalid mapping document: %w", err)
	}
	if decoder.Decode(new(yaml.Node)) != io.EOF || len(doc.Content) != 1 {
		return nil, nil, nil, errors.New("expected one mapping document")
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode || len(root.Content) != 2 || root.Content[0].Value != "mappings" || root.Content[1].Kind != yaml.SequenceNode {
		return nil, nil, nil, errors.New("expected a mappings array in stub-mappings.yaml")
	}
	seq := root.Content[1]
	names := make(map[string]bool, len(seq.Content))
	for _, node := range seq.Content {
		if node.Kind != yaml.MappingNode {
			return nil, nil, nil, errors.New("invalid mapping in stub-mappings.yaml")
		}
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == "name" {
				names[node.Content[i+1].Value] = true
			}
		}
	}
	return &doc, seq, names, nil
}

func localMappingSink(dir string) (mappingSink, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "stub-mappings.yaml")
	if err := (pullFile{path, []byte("mappings: []\n")}).publish(false); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	initial, err := readSyncFile(path, bundleLimit)
	if err != nil {
		return nil, err
	}
	if _, _, _, err := localBundleDocument(initial); err != nil {
		return nil, err
	}
	var mu sync.Mutex
	return func(ctx context.Context, name string, data []byte) error {
		mu.Lock()
		defer mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		// Coordinate multiple local recorder processes. Only the process
		// which created the lock can remove it.
		lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return fmt.Errorf("lock local recording: %w", err)
		}
		defer os.Remove(lock.Name())
		if err = lock.Close(); err != nil {
			return err
		}
		original, err := readSyncFile(path, bundleLimit)
		if err != nil {
			return err
		}
		doc, seq, names, err := localBundleDocument(original)
		if err != nil {
			return err
		}
		group := []json.RawMessage{data}
		if name == "" {
			var batch struct {
				Mappings []json.RawMessage `json:"mappings"`
			}
			if err := json.Unmarshal(data, &batch); err != nil {
				return err
			}
			group = batch.Mappings
		}
		isJSON := json.Valid(original)
		var additions []json.RawMessage
		for _, raw := range group {
			var entry struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(raw, &entry); err != nil || entry.Name == "" {
				return errors.New("missing recorded mapping name")
			}
			if names[entry.Name] {
				continue
			}
			if !isJSON {
				var item yaml.Node
				if err := yaml.Unmarshal(raw, &item); err != nil {
					return err
				}
				seq.Content = append(seq.Content, item.Content[0])
			}
			names[entry.Name] = true
			additions = append(additions, raw)
		}
		if len(additions) == 0 {
			if name != "" {
				return storage.ErrConflict
			}
			return nil
		}
		var encoded []byte
		if isJSON {
			// Bundles from pull are JSON. Keep numeric tokens and template
			// strings intact even when YAML would interpret a scalar differently.
			var bundle struct {
				Mappings []json.RawMessage `json:"mappings"`
			}
			if err = json.Unmarshal(original, &bundle); err != nil {
				return err
			}
			bundle.Mappings = append(bundle.Mappings, additions...)
			encoded, err = json.Marshal(bundle)
		} else {
			seq.Style &^= yaml.FlowStyle
			encoded, err = yaml.Marshal(doc)
		}
		if err != nil {
			return err
		}
		if len(encoded) > bundleLimit {
			return errors.New("local mappings exceed 20 MiB")
		}
		if _, err := parseMappingBundle(encoded, true); err != nil {
			return fmt.Errorf("validate recorded mappings: %w", err)
		}
		current, err := readSyncFile(path, bundleLimit)
		if err != nil {
			return err
		}
		if !bytes.Equal(original, current) {
			return errors.New("local mappings changed during recording")
		}
		return (pullFile{path, encoded}).publish(true)
	}, nil
}
