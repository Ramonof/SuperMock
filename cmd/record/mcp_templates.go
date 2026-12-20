package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"SuperStub/internal/domain/models"
)

type templateSearch struct {
	mcpPage
	Query string `json:"query,omitempty" jsonschema:"Case-insensitive substring of the name, slug, description, type or a tag."`
}

func (t *mcpTools) templates() {
	registerTool(t, "search_api_templates", "Search the SuperMock template catalogue. Returns template metadata, mapping counts and version digests.", readTool, t.searchTemplates)
	registerTool(t, "create_mock_api_from_template", "Create a new project using the exact slug and digest returned by search_api_templates. On HTTP 412 search again and review the new version.", addTool, t.createFromTemplate)
}

func (t *mcpTools) searchTemplates(ctx context.Context, in templateSearch) (any, error) {
	if _, _, err := in.bounds(0); err != nil {
		return nil, err
	}
	var catalog models.TemplateCatalogue
	if err := t.request(ctx, "GET", "/api-templates", nil, &catalog); err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(in.Query))
	matches := make([]models.TemplateSummary, 0, len(catalog.Templates))
	for _, entry := range catalog.Templates {
		for _, field := range append([]string{entry.Name, entry.Slug, entry.Description, entry.Type}, entry.Tags...) {
			if strings.Contains(strings.ToLower(field), q) {
				matches = append(matches, entry)
				break
			}
		}
	}
	start, end, err := in.bounds(len(matches))
	if err != nil {
		return nil, err
	}
	return map[string]any{"templates": matches[start:end], "total": len(matches)}, nil
}

type templateCreate struct {
	Slug     string `json:"slug" jsonschema:"Template slug from search_api_templates."`
	Digest   string `json:"digest" jsonschema:"Exact version digest from search_api_templates."`
	Name     string `json:"name" jsonschema:"New project name."`
	Hostname string `json:"hostname,omitempty" jsonschema:"Optional single DNS label for the HTTP mock."`
}

var mcpTemplateSlug = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)
var mcpTemplateDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (t *mcpTools) createFromTemplate(ctx context.Context, in templateCreate) (any, error) {
	if !mcpTemplateSlug.MatchString(in.Slug) || !mcpTemplateDigest.MatchString(in.Digest) {
		return nil, errors.New("use the slug and digest returned by search_api_templates")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 512 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return nil, errors.New("expected a project name up to 512 bytes without control characters")
	}
	payload := map[string]string{"digest": in.Digest}
	if in.Hostname != "" {
		label := strings.ToLower(in.Hostname)
		if !models.ValidMockLabel(label) {
			return nil, errors.New("hostname must be a single DNS label")
		}
		payload["hostname"] = label
	}
	data, _ := json.Marshal(payload)
	var result struct {
		ID       int
		Name     string
		Imported *int
	}
	path := "/api-templates/" + in.Slug + "/projects?name=" + url.QueryEscape(name)
	if err := t.request(ctx, "POST", path, data, &result); err != nil {
		return nil, err
	}
	if result.ID <= 0 || result.Name != name || result.Imported == nil || *result.Imported < 0 {
		return nil, errors.New("check project list before retrying creation")
	}
	return map[string]any{"id": strconv.Itoa(result.ID), "name": name, "imported": *result.Imported}, nil
}
