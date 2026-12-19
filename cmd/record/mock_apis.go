package main

import (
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
		case "list":
			return listMockAPIs(ctx, args[1:], stdout, stderr)
		}
	}
	return errors.New("use mock-apis list|pull|push")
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
