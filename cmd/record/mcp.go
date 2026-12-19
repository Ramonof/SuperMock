package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpTools struct {
	*mcp.Server
	recording mcpRecorder
	admin     *adminClient
	disabled  map[string]bool
	readOnly  bool
}

type toolAccess int

const (
	readTool toolAccess = iota
	addTool
	changeTool
)

func runMCP(ctx context.Context, args []string, stderr io.Writer) error {
	server, err := newMCPServer(args, stderr)
	if err != nil {
		return err
	}
	defer server.recording.close()
	return server.Run(ctx, &mcp.StdioTransport{})
}

func newMCPServer(args []string, stderr io.Writer) (*mcpTools, error) {
	flags := flag.NewFlagSet("mcp", flag.ContinueOnError)
	flags.SetOutput(stderr)
	api := flags.String("api", "", "SuperMock server URL, using SUPERMOCK_TOKEN")
	readOnly := flags.Bool("read-only", false, "expose only read operations")
	fileDir := flags.String("file-dir", "", "dedicated folder for MCP push and pull (off by default)")
	authFile := flags.String("http-auth-config", "", "explicit YAML header_token file for allowed HTTP origins")
	noAuth := flags.Bool("no-http-auth-injection", false, "never inject HTTP test credentials")
	origins := httpOrigins{}
	flags.Func("allow-http-origin", "additional HTTP(S) origin for make_http_request (repeatable)", origins.add)
	disabled := map[string]bool{}
	flags.Func("disabled-tools", "comma-separated MCP tools to disable", func(s string) error {
		for _, name := range strings.Split(s, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				return errors.New("empty disabled tool name")
			}
			disabled[name] = true
		}
		return nil
	})
	if err := flags.Parse(args); err != nil {
		return nil, err
	}
	if flags.NArg() != 0 {
		return nil, errors.New("unexpected mcp argument")
	}
	client, err := newAdminClient(*api)
	if err != nil {
		return nil, err
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "supermock", Version: "1.0.0"}, nil)
	tools := &mcpTools{Server: server, admin: client, disabled: disabled, readOnly: *readOnly}
	if err := tools.files(*fileDir); err != nil {
		return nil, err
	}
	tools.projects()
	tools.stubs()
	tools.journal()
	tools.sources()
	tools.sourceChanges()
	tools.settings()
	tools.documentation()
	var auth httpAuthMap
	if !*noAuth && !*readOnly && !disabled["make_http_request"] {
		auth, err = loadHTTPAuth(*authFile, client.token)
		if err != nil {
			return nil, err
		}
	}
	tools.httpRequests(origins, auth)
	tools.recordingTools(origins)
	for name := range disabled {
		return nil, fmt.Errorf("unknown disabled tool %q", name)
	}
	return tools, nil
}

func registerTool[I any](t *mcpTools, name, description string, access toolAccess, call func(context.Context, I) (any, error)) {
	if t.disabled[name] {
		delete(t.disabled, name)
		return
	}
	if t.readOnly && access != readTool {
		return
	}
	destructive := access == changeTool
	tool := &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: access == readTool, DestructiveHint: &destructive}}
	mcp.AddTool(t.Server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in I) (*mcp.CallToolResult, any, error) {
		out, err := call(ctx, in)
		if err != nil {
			return nil, nil, err
		}
		data, err := json.Marshal(out)
		if err != nil {
			return nil, nil, errors.New("could not encode tool response")
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
	})
}

// Management requests always use the CLI's configured origin. The token and
// raw error pages must never be returned as tool output.
func (t *mcpTools) request(ctx context.Context, method, path string, body []byte, dst any) error {
	return t.requestWithType(ctx, method, path, body, "application/json", dst)
}

func (t *mcpTools) requestWithType(ctx context.Context, method, path string, body []byte, mediaType string, dst any) error {
	return t.admin.requestWithType(ctx, method, path, body, mediaType, dst)
}

func (c *adminClient) requestWithType(ctx context.Context, method, path string, body []byte, mediaType string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid SuperMock request")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", mediaType)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return errors.New("could not reach SuperMock API")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("SuperMock API returned HTTP %d", resp.StatusCode)
	}
	if dst == nil {
		return nil
	}
	if csvData, ok := dst.(*[]byte); ok {
		media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if err != nil || media != "text/csv" {
			return errors.New("expected a CSV download")
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, models.MaxCSVBytes+1))
		if err != nil || len(data) > models.MaxCSVBytes {
			return errors.New("invalid or oversized CSV download")
		}
		*csvData = data
		return nil
	}
	const limit = 20 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, dst) != nil {
		return errors.New("invalid or oversized SuperMock response")
	}
	return nil
}

type mcpPage struct {
	Page  *int `json:"page,omitempty" jsonschema:"Page number starting at 1"`
	Limit *int `json:"limit,omitempty" jsonschema:"Maximum results per page. Omit to return all results."`
}

func (p mcpPage) bounds(total int) (int, int, error) {
	page, limit := 1, total
	if p.Page != nil {
		page = *p.Page
	}
	if p.Limit != nil {
		limit = *p.Limit
	}
	if page < 1 || p.Limit != nil && limit < 1 {
		return 0, 0, errors.New("page and limit must be positive")
	}
	if total == 0 || page-1 >= (total-1)/limit+1 {
		return total, total, nil
	}
	start := (page - 1) * limit
	return start, start + min(limit, total-start), nil
}

type projectSearch struct {
	mcpPage
	Query string `json:"query,omitempty" jsonschema:"Case-insensitive substring of the project name"`
}
type projectCreate struct {
	Hostname string `json:"hostname,omitempty" jsonschema:"Optional single DNS label for the HTTP mock, for example orders."`
	Name     string `json:"name"`
	Type     string `json:"type,omitempty" jsonschema:"openapi, graphql or grpc. A SuperMock project can serve all three."`
}
type mockAPI struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (t *mcpTools) projects() {
	registerTool(t, "who_am_i", "Identify the authenticated SuperMock account and role.", readTool, func(ctx context.Context, _ struct{}) (any, error) {
		// /validate-token also contains accessToken. Decode only public fields.
		var account struct {
			ID       int    `json:"id"`
			Username string `json:"user"`
			Role     string `json:"role"`
		}
		if err := t.request(ctx, "GET", "/validate-token", nil, &account); err != nil {
			return nil, err
		}
		if account.Username == "" {
			return nil, errors.New("missing account identity")
		}
		return map[string]any{"id": account.ID, "username": account.Username, "role": account.Role}, nil
	})
	registerTool(t, "search_my_mock_apis", "Find projects accessible to the current account. Use the returned string id as mockApiId.", readTool, func(ctx context.Context, in projectSearch) (any, error) {
		var projects []models.Project
		if err := t.request(ctx, "GET", "/projects", nil, &projects); err != nil {
			return nil, err
		}
		sort.Slice(projects, func(i, j int) bool { return projects[i].ID < projects[j].ID })
		q := strings.ToLower(in.Query)
		apis := make([]mockAPI, 0, len(projects))
		for _, p := range projects {
			if strings.Contains(strings.ToLower(p.Name), q) {
				apis = append(apis, mockAPI{strconv.Itoa(p.ID), p.Name})
			}
		}
		start, end, err := in.bounds(len(apis))
		if err != nil {
			return nil, err
		}
		return map[string]any{"mockApis": apis[start:end], "total": len(apis)}, nil
	})
	registerTool(t, "delete_mock_api", "Permanently delete a mock API including its stubs, request journal, contracts, settings and grants. Requires project administrator access.", changeTool, func(ctx context.Context, in apiTarget) (any, error) {
		id, err := in.projectID()
		if err != nil {
			return nil, err
		}
		if err := t.request(ctx, "DELETE", "/mock-apis/"+id, nil, nil); err != nil {
			return nil, err
		}
		return map[string]string{"deleted": id}, nil
	})
	registerTool(t, "create_mock_api", "Create a SuperMock project. Set hostname to also serve HTTP stubs on a dedicated subdomain without /projects/{id}.", addTool, func(ctx context.Context, in projectCreate) (any, error) {
		name := strings.TrimSpace(in.Name)
		if name == "" || strings.ContainsRune(name, 0) {
			return nil, errors.New("expected a project name")
		}
		switch strings.ToLower(in.Type) {
		case "", "openapi", "graphql", "grpc":
		default:
			return nil, errors.New("unsupported project type")
		}
		if in.Hostname != "" {
			label := strings.ToLower(in.Hostname)
			if !models.ValidMockLabel(label) {
				return nil, errors.New("hostname must be a single DNS label")
			}
			data, _ := json.Marshal(map[string]any{"mockApi": map[string]string{"name": name, "hostname": label}})
			var result struct {
				API models.MockAPI `json:"mockApi"`
			}
			if err := t.request(ctx, "POST", "/mock-apis", data, &result); err != nil {
				return nil, err
			}
			p := result.API
			if p.ID <= 0 || p.Name != name || p.Hostname != label || !strings.HasPrefix(p.Host, label+".") {
				return nil, errors.New("check project list before retrying creation")
			}
			return p, nil
		}
		// Older SuperMock deployments still support creation without a host.
		data, _ := json.Marshal(map[string]string{"name": name})
		var p models.Project
		if err := t.request(ctx, "POST", "/projects", data, &p); err != nil {
			return nil, err
		}
		if p.ID <= 0 || p.Name != name {
			return nil, errors.New("check project list before retrying creation")
		}
		return mockAPI{strconv.Itoa(p.ID), p.Name}, nil
	})
}
