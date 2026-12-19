package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
)

type apiTarget struct {
	MockAPIID string `json:"mockApiId" jsonschema:"Positive SuperMock project ID as a string"`
}

func (a apiTarget) projectID() (string, error) {
	n, err := strconv.ParseInt(a.MockAPIID, 10, 32)
	if err != nil || n < 1 {
		return "", errors.New("invalid mockApiId")
	}
	return strconv.FormatInt(n, 10), nil
}

func (a apiTarget) path() (string, error) {
	id, err := a.projectID()
	if err != nil {
		return "", err
	}
	return "/projects/" + id, nil
}

type stubTarget struct {
	apiTarget
	StubID string `json:"stubId" jsonschema:"ID returned by search_stub_mappings"`
}

func (s stubTarget) path() (string, error) {
	base, err := s.apiTarget.path()
	if err != nil {
		return "", err
	}
	id, err := strconv.ParseInt(s.StubID, 10, 32)
	if err != nil || id < 1 {
		return "", errors.New("invalid stubId")
	}
	return base + "/stub/" + strconv.FormatInt(id, 10), nil
}

type stubSearch struct {
	apiTarget
	mcpPage
	Name   string `json:"name,omitempty" jsonschema:"Regular expression matching the stub name"`
	Method string `json:"method,omitempty" jsonschema:"Regular expression matching the HTTP method"`
	URL    string `json:"url,omitempty" jsonschema:"Regular expression matching the URL or path pattern"`
	Status *int   `json:"responseStatus,omitempty" jsonschema:"Exact HTTP response status"`
}

type stubImport struct {
	apiTarget
	Stubs string `json:"stubsJson" jsonschema:"JSON text containing one WireMock mapping, an array or a mappings bundle"`
}
type stubUpdate struct {
	stubTarget
	Stub string `json:"stubJson" jsonschema:"JSON text for a complete replacement WireMock mapping"`
}

func (t *mcpTools) stubs() {
	registerTool(t, "search_stub_mappings", "Search REST stubs by name, method, URL pattern or status. Non-portable stubs are listed separately.", readTool, t.searchStubs)
	registerTool(t, "import_stubs_to_mock_api", "Add WireMock mappings to a project atomically. Existing names and routes are protected.", addTool, t.importStubs)
	registerTool(t, "update_stub_mapping", "Replace one REST stub by ID with a complete WireMock mapping.", changeTool, t.updateStub)
	registerTool(t, "delete_stub_mapping", "Delete one REST stub by its project and stub IDs.", changeTool, func(ctx context.Context, in stubTarget) (any, error) {
		path, err := in.path()
		if err != nil {
			return nil, err
		}
		if err := t.request(ctx, "DELETE", path, nil, nil); err != nil {
			return nil, err
		}
		return map[string]string{"deleted": in.StubID}, nil
	})
	registerTool(t, "clear_mock_api", "Remove all exportable REST mappings from the project. Fails without clearing if any stub cannot be exported or the snapshot changes.", changeTool, func(ctx context.Context, in apiTarget) (any, error) {
		base, err := in.path()
		if err != nil {
			return nil, err
		}
		path := base + "/wiremock"
		data, err := t.admin.download(ctx, path, 20<<20, false)
		if err != nil {
			return nil, err
		}
		var snapshot struct {
			Mappings []json.RawMessage `json:"mappings"`
		}
		if json.Unmarshal(data, &snapshot) != nil || snapshot.Mappings == nil {
			return nil, errors.New("invalid mappings snapshot")
		}
		_, err = t.admin.replaceMappings(ctx, mappingUpload{path: path, body: []byte(`{"mappings":[]}`), tag: mappingETag(data)})
		if err != nil {
			return nil, err
		}
		return map[string]int{"deleted": len(snapshot.Mappings)}, nil
	})
}

func stubPattern(s models.RestStub) string {
	if u := s.URLCondition(); u != nil {
		switch {
		case u.PathTemplate != nil:
			return u.PathTemplate.Template
		case u.EqualTo != "":
			return u.EqualTo
		case u.Matches != "":
			return u.Matches
		case u.PathMatches != "":
			return u.PathMatches
		}
	}
	if s.Path == "*" {
		return ".*"
	}
	return s.Path
}

func (t *mcpTools) searchStubs(ctx context.Context, in stubSearch) (any, error) {
	base, err := in.path()
	if err != nil {
		return nil, err
	}
	if in.Status != nil && (*in.Status < 100 || *in.Status > 599) {
		return nil, errors.New("invalid responseStatus")
	}
	var patterns [3]*regexp.Regexp
	for i, raw := range []string{in.Name, in.Method, in.URL} {
		if len(raw) > 4096 {
			return nil, errors.New("filter pattern is too long")
		}
		patterns[i], err = regexp.Compile(raw)
		if err != nil {
			return nil, errors.New("invalid regular expression")
		}
	}
	var rows []models.RestStub
	if err := t.request(ctx, "GET", base+"/stub", nil, &rows); err != nil {
		return nil, err
	}
	matches := rows[:0]
	for _, s := range rows {
		status := s.ResponseStatus
		if status == 0 {
			status = 200
		}
		if (in.Status == nil || *in.Status == status) && patterns[0].MatchString(s.Name) && patterns[1].MatchString(s.Method) && patterns[2].MatchString(stubPattern(s)) {
			matches = append(matches, s)
		}
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].ID < matches[j].ID })
	start, end, err := in.bounds(len(matches))
	if err != nil {
		return nil, err
	}
	mappings := []json.RawMessage{}
	unsupported := []map[string]string{}
	for _, s := range matches[start:end] {
		data, err := rest.WireStubJSON(s)
		if err != nil {
			unsupported = append(unsupported, map[string]string{"id": strconv.Itoa(s.ID), "name": s.Name, "method": s.Method, "url": stubPattern(s)})
			continue
		}
		mappings = append(mappings, data)
	}
	return map[string]any{"mappings": mappings, "unsupported": unsupported, "total": len(matches)}, nil
}

func (t *mcpTools) importStubs(ctx context.Context, in stubImport) (any, error) {
	base, err := in.path()
	if err != nil {
		return nil, err
	}
	raw := strings.TrimSpace(in.Stubs)
	if strings.HasPrefix(raw, "[") {
		raw = `{"mappings":` + raw + "}"
	}
	if len(raw) > 5<<20 || !json.Valid([]byte(raw)) {
		return nil, errors.New("expected WireMock JSON up to 5 MiB")
	}
	var result struct {
		Imported *int `json:"imported"`
	}
	if err := t.request(ctx, "POST", base+"/wiremock", []byte(raw), &result); err != nil {
		return nil, err
	}
	if result.Imported == nil {
		return nil, errors.New("missing import count")
	}
	return result, nil
}

func (t *mcpTools) updateStub(ctx context.Context, in stubUpdate) (any, error) {
	path, err := in.path()
	if err != nil {
		return nil, err
	}
	project, _ := strconv.Atoi(in.MockAPIID)
	id, _ := strconv.Atoi(in.StubID)
	if len(in.Stub) > 5<<20 {
		return nil, errors.New("mapping exceeds 5 MiB")
	}
	s, err := rest.ParseWireStub([]byte(in.Stub), project, id)
	if err != nil {
		return nil, fmt.Errorf("invalid mapping: %w", err)
	}
	data, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	if err := t.request(ctx, "PUT", path, data, nil); err != nil {
		return nil, err
	}
	return map[string]string{"updated": strconv.Itoa(id)}, nil
}
