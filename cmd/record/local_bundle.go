package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"SuperStub/internal/storage"
	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

const bundleLimit = 20 << 20

// Keep comments and scalar types in an existing YAML document. Reject
// unexpected document shapes before making any changes to the service file.
func localBundleDocument(data []byte) (*yaml.Node, recordedBundle, error) {
	var bundle recordedBundle
	raw, err := parseMappingBundle(data, true)
	if err != nil {
		return nil, bundle, err
	}
	if err = json.Unmarshal(raw, &bundle); err != nil {
		return nil, bundle, err
	}
	var doc yaml.Node
	if err = yaml.Unmarshal(data, &doc); err != nil {
		return nil, bundle, err
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode || len(root.Content) != 2 || root.Content[0].Value != "mappings" || root.Content[1].Kind != yaml.SequenceNode {
		return nil, bundle, errors.New("expected a mappings array in stub-mappings.yaml")
	}
	for _, node := range root.Content[1].Content {
		if node.Kind != yaml.MappingNode {
			return nil, bundle, errors.New("invalid mapping in stub-mappings.yaml")
		}
	}
	return &doc, bundle, nil
}

func encodeRecordedBundle(doc *yaml.Node, bundle recordedBundle, changed map[int]bool, isJSON bool) ([]byte, error) {
	if isJSON {
		return json.Marshal(bundle)
	}
	seq := doc.Content[0].Content[1]
	seq.Style &^= yaml.FlowStyle
	for index, raw := range bundle.Mappings {
		if !changed[index] {
			continue
		}
		var item yaml.Node
		if err := yaml.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		if index >= len(seq.Content) {
			seq.Content = append(seq.Content, item.Content[0])
		} else {
			old := seq.Content[index]
			node := item.Content[0]
			node.HeadComment, node.LineComment, node.FootComment = old.HeadComment, old.LineComment, old.FootComment
			seq.Content[index] = node
		}
	}
	return yaml.Marshal(doc)
}

func localMappingSink(dir string) (mappingSink, error) {
	return localMappingSinkWithPolicy(dir, ignoreDuplicates)
}

func localMappingSinkWithPolicy(dir string, policy duplicatePolicy) (mappingSink, error) {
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
	if _, _, err := localBundleDocument(initial); err != nil {
		return nil, err
	}
	var session string
	if policy == createScenarios {
		id, e := uuid.NewRandom()
		if e != nil {
			return nil, e
		}
		session = id.String()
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
		doc, bundle, err := localBundleDocument(original)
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
		var changed map[int]bool
		if policy == createScenarios {
			changed, err = bundle.addScenarios(group, session)
		} else {
			changed, err = bundle.merge(group, policy)
		}
		if err != nil {
			return err
		}
		if len(changed) == 0 {
			if name != "" {
				return storage.ErrConflict
			}
			return nil
		}
		encoded, err := encodeRecordedBundle(doc, bundle, changed, json.Valid(original))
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
