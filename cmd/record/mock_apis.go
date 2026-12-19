package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"SuperStub/internal/domain/models"
)

func mockAPIsCommand(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) > 0 {
		switch args[0] {
		case "pull", "push":
			return syncAPIs(ctx, args, stdout, stderr)
		case "create":
			return createMockAPICommand(ctx, args[1:], stdout, stderr)
		case "delete":
			return deleteMockAPICommand(ctx, args[1:], stdin, stdout, stderr)
		case "list":
			return listMockAPIs(ctx, args[1:], stdout, stderr)
		}
	}
	return errors.New("use mock-apis list|create|delete|pull|push")
}

// Both MCP and the CLI filter the authenticated account's project list.
// Sort before paging so that the two clients agree on page boundaries.
func (c *adminClient) matchingAPIs(ctx context.Context, query string) ([]mockAPI, error) {
	var projects []models.Project
	if err := c.requestWithType(ctx, "GET", "/projects", nil, "", &projects); err != nil {
		return nil, err
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].ID < projects[j].ID })
	q := strings.ToLower(query)
	apis := make([]mockAPI, 0, len(projects))
	for _, p := range projects {
		if p.ID <= 0 {
			return nil, errors.New("invalid project identifier")
		}
		if strings.Contains(strings.ToLower(p.Name), q) {
			apis = append(apis, mockAPI{strconv.Itoa(p.ID), p.Name})
		}
	}
	return apis, nil
}

func listMockAPIs(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("mock-apis list", flag.ContinueOnError)
	flags.SetOutput(stderr)
	api := flags.String("api", "", "SuperMock server URL, using SUPERMOCK_TOKEN")
	page := flags.Int("page", 1, "page number, starting at 1")
	limit := flags.Int("limit", 20, "maximum results per page")
	query := flags.String("query", "", "case-insensitive substring of the project name")
	var output string
	flags.StringVar(&output, "output", "text", "text or json")
	flags.StringVar(&output, "o", "text", "alias for --output")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if err := nestedDefaults(flags, "mock-apis", "list", "page", "limit", "query", "output"); err != nil {
		return err
	}
	if flags.NArg() != 0 || output != "text" && output != "json" || *page < 1 || *limit < 1 {
		return errors.New("expected positive page and limit and --output text or json")
	}
	client, err := newAdminClient(*api)
	if err != nil {
		return err
	}
	apis, err := client.matchingAPIs(ctx, *query)
	if err != nil {
		return err
	}
	start, end, err := (mcpPage{Page: page, Limit: limit}).bounds(len(apis))
	if err != nil {
		return err
	}
	if output == "json" {
		return json.NewEncoder(stdout).Encode(map[string]any{"mockApis": apis[start:end], "total": len(apis), "page": *page, "limit": *limit})
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME")
	for _, entry := range apis[start:end] {
		fmt.Fprintf(w, "%s\t%s\n", entry.ID, sourceLabel(entry.Name))
	}
	if err = w.Flush(); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "Showing %d of %d (page %d)\n", end-start, len(apis), *page)
	return err
}

func createMockAPICommand(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("mock-apis create", flag.ContinueOnError)
	flags.SetOutput(stderr)
	api := flags.String("api", "", "SuperMock server URL, using SUPERMOCK_TOKEN")
	var input projectCreate
	flags.StringVar(&input.Hostname, "hostname", "", "single DNS label for HTTP mocks")
	flags.StringVar(&input.Hostname, "o", "", "alias for --hostname")
	flags.StringVar(&input.Type, "type", "REST", "REST, Unstructured, GraphQL or gRPC connection instructions")
	flags.StringVar(&input.Type, "t", "REST", "alias for --type")
	names, err := commandOperands(flags, args)
	if err != nil {
		return err
	}
	if err := nestedDefaults(flags, "mock-apis", "create", "type", "hostname"); err != nil {
		return err
	}
	if len(names) != 1 || input.Type == "" {
		return errors.New("expected one mock API name and a valid type")
	}
	input.Name = names[0]
	client, err := newAdminClient(*api)
	if err != nil {
		return err
	}
	created, err := client.createMockAPI(ctx, input)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Created mock API %d (%s)\n", created.ID, sourceLabel(created.Name))
	if created.Host != "" {
		fmt.Fprintln(stdout, "HTTP host:", sourceLabel(created.Host))
	}
	if strings.EqualFold(input.Type, "grpc") {
		_, err = fmt.Fprintf(stdout, "gRPC metadata: x-project-id: %d\n", created.ID)
	} else {
		_, err = fmt.Fprintf(stdout, "HTTP base path: /projects/%d\n", created.ID)
	}
	return err
}

func (c *adminClient) createMockAPI(ctx context.Context, in projectCreate) (models.MockAPI, error) {
	var empty models.MockAPI
	name := strings.TrimSpace(in.Name)
	if name == "" || strings.ContainsRune(name, 0) {
		return empty, errors.New("expected a project name")
	}
	switch strings.ToLower(in.Type) {
	case "", "rest", "openapi", "unstructured", "graphql", "grpc":
	default:
		return empty, errors.New("unsupported project type")
	}
	if in.Hostname != "" {
		label := strings.ToLower(in.Hostname)
		if !models.ValidMockLabel(label) {
			return empty, errors.New("hostname must be a single DNS label")
		}
		data, _ := json.Marshal(map[string]any{"mockApi": map[string]string{"name": name, "hostname": label}})
		var result struct {
			API models.MockAPI `json:"mockApi"`
		}
		if err := c.requestWithType(ctx, "POST", "/mock-apis", data, "application/json", &result); err != nil {
			return empty, err
		}
		p := result.API
		if p.ID <= 0 || p.Name != name || p.Hostname != label || !strings.HasPrefix(p.Host, label+".") {
			return empty, errors.New("check project list before retrying creation")
		}
		return p, nil
	}
	// Older SuperMock deployments still support creation without a host.
	data, _ := json.Marshal(map[string]string{"name": name})
	var p models.Project
	if err := c.requestWithType(ctx, "POST", "/projects", data, "application/json", &p); err != nil {
		return empty, err
	}
	if p.ID <= 0 || p.Name != name {
		return empty, errors.New("check project list before retrying creation")
	}
	return models.MockAPI{ID: p.ID, Name: p.Name}, nil
}

func deleteMockAPICommand(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("mock-apis delete", flag.ContinueOnError)
	flags.SetOutput(stderr)
	api := flags.String("api", "", "SuperMock server URL, using SUPERMOCK_TOKEN")
	var force bool
	flags.BoolVar(&force, "force", false, "permanently delete without confirmation")
	flags.BoolVar(&force, "f", false, "alias for --force")
	ids, err := commandOperands(flags, args)
	if err != nil {
		return err
	}
	if len(ids) != 1 {
		return errors.New("expected one mock API ID")
	}
	id, err := (apiTarget{MockAPIID: ids[0]}).projectID()
	if err != nil {
		return err
	}
	client, err := newAdminClient(*api)
	if err != nil {
		return err
	}
	path := "/mock-apis/" + id
	if !force {
		var result struct {
			API mockAPI `json:"mockApi"`
		}
		if err = client.requestWithType(ctx, "GET", path, nil, "", &result); err != nil {
			return err
		}
		if result.API.ID != id || result.API.Name == "" {
			return errors.New("could not verify the selected mock API")
		}
		if _, err = fmt.Fprintf(stderr, "Permanently delete %q (ID %s) at %s, including stubs and request history? Type yes to confirm: ", sourceLabel(result.API.Name), id, client.base); err != nil {
			return err
		}
		answer := bufio.NewScanner(stdin)
		if !answer.Scan() || !strings.EqualFold(strings.TrimSpace(answer.Text()), "yes") {
			return errors.New("deletion cancelled")
		}
	}
	if err = client.requestWithType(ctx, "DELETE", path, nil, "", nil); err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, "Deleted mock API", id)
	return err
}
