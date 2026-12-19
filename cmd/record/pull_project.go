package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"SuperStub/internal/domain/models"
	"gopkg.in/yaml.v3"
)

type pullSelection struct {
	keys    []string
	batches map[string][]pullFile
	edit    *syncManifestEdit
}

// Match configured names first. An ID can refer to both an HTTP and a gRPC
// service since a single SuperMock project can expose both protocols.
func (c *adminClient) selectPull(ctx context.Context, manifest string, original []byte, m recorderManifest, keys []string, canAdd bool) (pullSelection, error) {
	plan := pullSelection{batches: make(map[string][]pullFile)}
	byID := map[int][]string{}
	for key, s := range m.Services {
		byID[s.Project] = append(byID[s.Project], key)
	}
	size := 0
	for _, key := range keys {
		if _, ok := m.Services[key]; ok {
			plan.keys = append(plan.keys, key)
			continue
		}
		n, err := strconv.ParseInt(key, 10, 32)
		if err != nil || n < 1 || strconv.FormatInt(n, 10) != key {
			return plan, fmt.Errorf("unknown service %q", key)
		}
		id := int(n)
		if found := byID[id]; len(found) > 0 {
			sort.Strings(found)
			plan.keys = append(plan.keys, found...)
			continue
		}
		if !canAdd {
			return plan, fmt.Errorf("project %d is not configured in this environment", id)
		}
		if plan.edit == nil {
			plan.edit, err = newSyncEdit(manifest, original, m.API)
			if err != nil {
				return plan, err
			}
		}
		services, err := c.discoverProject(ctx, id)
		if err != nil {
			return plan, fmt.Errorf("project %d: %w", id, err)
		}
		for _, service := range services {
			if err = plan.add(m, service); err != nil {
				return plan, err
			}
			byID[id] = append(byID[id], service.key)
			for _, f := range service.files {
				size += len(f.body)
			}
			if size > 64<<20 {
				return plan, errors.New("pull exceeds 64 MiB; select fewer services")
			}
		}
	}
	return plan, nil
}

type discoveredService struct {
	key, name, kind, id string
	files               []pullFile
}

func (p *pullSelection) add(m recorderManifest, s discoveredService) error {
	// Generated paths depend only on the validated numeric ID, never on a
	// display name supplied by the server. Do not adopt unrelated local files.
	dir, err := pullDirectory(p.edit.path, s.key, s.key)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("new service requires an unused directory: %s", dir)
	}
	for name, other := range m.Services {
		existing, err := pullDirectory(p.edit.path, name, other.Path)
		if strings.EqualFold(name, s.key) || err == nil && strings.EqualFold(existing, dir) {
			return fmt.Errorf("service %q already reserves %s", name, s.key)
		}
	}
	port, err := nextServicePort(m)
	if err != nil {
		return err
	}
	id, _ := strconv.Atoi(s.id)
	m.Services[s.key] = recorderService{Name: s.name, Type: s.kind, CloudID: s.id, Project: id, Path: s.key, Port: port}
	entry := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		yamlString("name"), yamlString(s.name), yamlString("type"), yamlString(s.kind),
		yamlString("cloud_id"), yamlString(s.id), yamlString("path"), yamlString(s.key),
		yamlString("port"), {Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(port)},
	}}
	p.edit.services.Content = append(p.edit.services.Content, yamlString(s.key), entry)
	for i := range s.files {
		s.files[i].path = filepath.Join(dir, s.files[i].path)
	}
	p.keys = append(p.keys, s.key)
	p.batches[s.key] = s.files
	return nil
}

func (c *adminClient) discoverProject(ctx context.Context, id int) ([]discoveredService, error) {
	key := strconv.Itoa(id)
	var result struct {
		API models.MockAPI `json:"mockApi"`
	}
	if err := c.requestWithType(ctx, "GET", "/mock-apis/"+key, nil, "", &result); err != nil {
		return nil, err
	}
	name := result.API.Name
	if result.API.ID != id || strings.TrimSpace(name) == "" || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return nil, errors.New("invalid project identity")
	}
	base := "/projects/" + key
	httpFiles, hasHTTP, err := c.readHTTPMappings(ctx, base, "")
	if err != nil {
		return nil, err
	}
	openapi, err := c.download(ctx, base+"/openapi-contract", 2<<20, true)
	if err != nil {
		return nil, err
	}
	graph, err := c.download(ctx, base+"/graphql-schema", 2<<20, true)
	if err != nil {
		return nil, err
	}
	grpcFiles, err := c.readGRPCService(ctx, base, "", id)
	if err != nil {
		return nil, err
	}
	var out []discoveredService
	if hasDescriptor(grpcFiles) {
		out = append(out, discoveredService{"api-" + key + "-grpc", name + " (gRPC)", "gRPC", key, grpcFiles})
	}
	if len(out) == 0 || hasHTTP || openapi != nil || graph != nil {
		kind := "REST"
		if openapi != nil {
			httpFiles = append(httpFiles, pullFile{"openapi.yaml", openapi})
		}
		if graph != nil {
			kind = "GraphQL"
			httpFiles = append(httpFiles, pullFile{"schema.graphql", graph})
		}
		out = append(out, discoveredService{"api-" + key, name, kind, key, c.versionedHTTPFiles("", id, httpFiles)})
	}
	return out, nil
}

func hasDescriptor(files []pullFile) bool {
	for _, file := range files {
		if file.path == "grpc.dsc" && file.body != nil {
			return true
		}
	}
	return false
}
