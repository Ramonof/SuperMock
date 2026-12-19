package main

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"SuperStub/internal/directory"
	"SuperStub/internal/domain/models"
)

type sourceTarget struct {
	ID string `json:"dataSourceId" jsonschema:"Source directory ID returned by list_data_sources"`
}

func (in sourceTarget) path() (string, error) {
	id, err := strconv.ParseInt(in.ID, 10, 32)
	if err != nil || id < 1 {
		return "", errors.New("invalid dataSourceId")
	}
	return "/data-sources/" + strconv.FormatInt(id, 10), nil
}

type sourceSearch struct {
	Q     string `json:"q,omitempty" jsonschema:"Case-insensitive part of the source name"`
	Page  *int   `json:"page,omitempty" jsonschema:"Page starting at 1"`
	Limit *int   `json:"limit,omitempty" jsonschema:"1 to 100 results per page. Default 20."`
}

func (t *mcpTools) sources() {
	registerTool(t, "list_data_sources", "List accessible CSV and database sources by directory role.", readTool, t.listSources)
	registerTool(t, "get_data_source", "Read a source's metadata without retrieving any rows or connection credentials.", readTool, t.getSource)
	registerTool(t, "get_data_source_data", "Download CSV contents. Database export requires source admin and is limited to 10000 rows and 2 MiB.", readTool, func(ctx context.Context, in sourceTarget) (any, error) {
		path, err := in.path()
		if err != nil {
			return nil, err
		}
		var data []byte
		if err := t.request(ctx, "GET", path+"/data", nil, &data); err != nil {
			return nil, err
		}
		return map[string]string{"csvData": string(data)}, nil
	})
}

func (t *mcpTools) listSources(ctx context.Context, in sourceSearch) (any, error) {
	return t.admin.findSources(ctx, in)
}

type sourcePage struct {
	Sources []map[string]string `json:"dataSources"`
	Meta    map[string]int      `json:"meta"`
}

func (c *adminClient) findSources(ctx context.Context, in sourceSearch) (*sourcePage, error) {
	q := url.Values{"q": {in.Q}}
	if in.Page != nil {
		q.Set("page", strconv.Itoa(*in.Page))
	}
	if in.Limit != nil {
		q.Set("limit", strconv.Itoa(*in.Limit))
	}
	u := &url.URL{Path: "/data-sources", RawQuery: q.Encode()}
	if _, err := directory.Parse(u); err != nil {
		return nil, err
	}
	var page struct {
		Sources []models.SourceEntry `json:"dataSources"`
		Meta    map[string]int       `json:"meta"`
	}
	if err := c.requestWithType(ctx, "GET", u.RequestURI(), nil, "", &page); err != nil {
		return nil, err
	}
	entries := make([]map[string]string, 0, len(page.Sources))
	for _, source := range page.Sources {
		entries = append(entries, map[string]string{"id": strconv.Itoa(source.ID), "mockApiId": strconv.Itoa(source.ProjectID), "name": source.Name, "type": strings.ToUpper(source.Kind), "role": source.Role})
	}
	return &sourcePage{entries, page.Meta}, nil
}

func (c *adminClient) sourceMetadata(ctx context.Context, in sourceTarget) (*models.SourceMetadata, error) {
	path, err := in.path()
	if err != nil {
		return nil, err
	}
	var result struct {
		Source models.SourceMetadata `json:"dataSource"`
	}
	if err := c.requestWithType(ctx, "GET", path+"/metadata", nil, "", &result); err != nil {
		return nil, err
	}
	m := result.Source
	if path != "/data-sources/"+strconv.Itoa(m.ID) || m.Kind != "csv" && m.Kind != "database" {
		return nil, errors.New("unexpected source metadata")
	}
	return &m, nil
}

func (t *mcpTools) getSource(ctx context.Context, in sourceTarget) (any, error) {
	m, err := t.admin.sourceMetadata(ctx, in)
	if err != nil {
		return nil, err
	}
	return struct {
		models.SourceMetadata
		ID        string `json:"id"`
		Type      string `json:"type"`
		MockAPIID string `json:"mockApiId"`
	}{*m, strconv.Itoa(m.ID), strings.ToUpper(m.Kind), strconv.Itoa(m.ProjectID)}, nil
}
