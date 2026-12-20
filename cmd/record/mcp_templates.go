package main

import "context"

type templateSearch struct {
	mcpPage
	Query string `json:"query,omitempty" jsonschema:"Case-insensitive substring of the name, slug, description, type or a tag."`
}

func (t *mcpTools) templates() {
	registerTool(t, "search_api_templates", "Search workspace templates and built-in API examples. Returns template metadata, mapping counts and version digests.", readTool, t.searchTemplates)
	registerTool(t, "create_mock_api_from_template", "Create a new project using the exact slug and digest returned by search_api_templates. On HTTP 412 search again and review the new version.", addTool, t.createFromTemplate)
}

func (t *mcpTools) searchTemplates(ctx context.Context, in templateSearch) (any, error) {
	return t.admin.findTemplates(ctx, in)
}

type templateCreate struct {
	Slug     string `json:"slug" jsonschema:"Template slug from search_api_templates."`
	Digest   string `json:"digest" jsonschema:"Exact version digest from search_api_templates."`
	Name     string `json:"name" jsonschema:"New project name."`
	Hostname string `json:"hostname,omitempty" jsonschema:"Optional single DNS label for the HTTP mock."`
}

func (t *mcpTools) createFromTemplate(ctx context.Context, in templateCreate) (any, error) {
	return t.admin.createFromTemplate(ctx, in)
}
