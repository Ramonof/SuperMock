package main

import (
	"SuperStub/internal/domain/models"
	"context"
	"strings"
)

type templateSearch struct {
	mcpPage
	Query string `json:"query,omitempty" jsonschema:"Case-insensitive substring of the name, slug, description, type or a tag."`
}

func (t *mcpTools) templates() {
	registerTool(t, "search_api_templates", "Search the SuperMock template catalogue. Returns template metadata, mapping counts and version digests.", readTool, t.searchTemplates)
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
