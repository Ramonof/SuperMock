package main

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type localServiceRef struct {
	config, key string
	assignPort  bool
	create      bool
}

func mappingValue(m *yaml.Node, key string) *yaml.Node {
	if m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func nextServicePort(manifest recorderManifest) (int, error) {
	used := map[int]bool{}
	for _, service := range manifest.Services {
		used[service.Port] = true
		if service.HTTPS != nil {
			used[service.HTTPS.Port] = true
		}
	}
	for port := 8001; port <= 65535; port++ {
		if used[port] {
			continue
		}
		listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err == nil {
			listener.Close()
			return port, nil
		}
	}
	return 0, errors.New("no available local service port")
}

// Re-read under a sibling lock so two recorders cannot drop each other's
// changes. Edit the YAML tree to preserve comments and unrelated settings.
func (ref localServiceRef) prepare(dir string, policy duplicatePolicy) (mappingSink, error) {
	if ref.create {
		if err := os.MkdirAll(filepath.Dir(ref.config), 0700); err != nil {
			return nil, err
		}
	}
	lock, err := os.OpenFile(ref.config+".lock", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, fmt.Errorf("lock service manifest: %w", err)
	}
	defer os.Remove(lock.Name())
	if err = lock.Close(); err != nil {
		return nil, err
	}
	original, err := readSyncFile(ref.config, 4<<20)
	missing := ref.create && errors.Is(err, os.ErrNotExist)
	if missing {
		original = []byte("services: {}\n")
	} else if err != nil {
		return nil, err
	}
	var manifest recorderManifest
	if err = decodeRecorderYAML(ref.config, original, &manifest); err != nil {
		return nil, err
	}
	service, ok := manifest.Services[ref.key]
	if ok && ref.create {
		return nil, errors.New("local service already exists")
	}
	if !ok && !ref.create {
		return nil, errors.New("recording service was removed")
	}
	switch strings.ToLower(service.Type) {
	case "", "rest", "http", "graphql", "unstructured":
	default:
		return nil, errors.New("local service no longer supports HTTP recording")
	}
	resolved, err := pullDirectory(ref.config, ref.key, service.Path)
	if err != nil || resolved != dir {
		return nil, errors.New("local recording path changed")
	}
	if service.Path != "" {
		return localMappingSinkWithPolicy(dir, policy)
	}
	for name, other := range manifest.Services {
		if name == ref.key {
			continue
		}
		if path, e := pullDirectory(ref.config, name, other.Path); e == nil && strings.EqualFold(filepath.Clean(path), filepath.Clean(dir)) {
			return nil, fmt.Errorf("service %q already uses this local recording directory", name)
		}
	}
	var doc yaml.Node
	if err = yaml.Unmarshal(original, &doc); err != nil {
		return nil, err
	}
	services := mappingValue(doc.Content[0], "services")
	if services == nil || services.Anchor != "" {
		return nil, errors.New("expected an explicit services mapping")
	}
	entry := mappingValue(services, ref.key)
	if ref.create {
		if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("new service requires an unused directory")
		}
		if services.Kind != yaml.MappingNode {
			return nil, errors.New("expected a services mapping")
		}
		entry = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		services.Content = append(services.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: ref.key}, entry)
	}
	if entry == nil || entry.Kind != yaml.MappingNode || entry.Anchor != "" || mappingValue(entry, "<<") != nil {
		return nil, errors.New("set path explicitly on an aliased or inherited service")
	}
	path := mappingValue(entry, "path")
	if path == nil {
		path = &yaml.Node{}
		entry.Content = append(entry.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "path", Tag: "!!str"}, path)
	}
	if path.Anchor != "" || path.Kind == yaml.AliasNode {
		return nil, errors.New("set path explicitly on an aliased field")
	}
	path.Kind, path.Tag, path.Value = yaml.ScalarNode, "!!str", ref.key
	if ref.assignPort && service.HTTPS == nil && mappingValue(entry, "port") == nil {
		port, err := nextServicePort(manifest)
		if err != nil {
			return nil, err
		}
		entry.Content = append(entry.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "port"}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(port)})
	}
	updated, err := yaml.Marshal(&doc)
	if err != nil {
		return nil, err
	}
	sink, err := localMappingSinkWithPolicy(dir, policy)
	if err != nil {
		return nil, err
	}
	if missing {
		if err = (pullFile{ref.config, updated}).publish(false); err != nil {
			return nil, err
		}
		return sink, nil
	}
	current, err := readSyncFile(ref.config, 4<<20)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(current, original) {
		return nil, errors.New("service manifest changed during recording setup")
	}
	if err = (pullFile{ref.config, updated}).publish(true); err != nil {
		return nil, err
	}
	return sink, nil
}
