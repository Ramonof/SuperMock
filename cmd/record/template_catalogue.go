package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	"SuperStub/internal/domain/models"
)

type templateResults struct {
	Templates []models.TemplateSummary `json:"templates"`
	Total     int                      `json:"total"`
}

func (c *adminClient) findTemplates(ctx context.Context, in templateSearch) (templateResults, error) {
	if _, _, err := in.bounds(0); err != nil {
		return templateResults{}, err
	}
	var catalog models.TemplateCatalogue
	if err := c.requestWithType(ctx, "GET", "/api-templates?includeBuiltins=true", nil, "", &catalog); err != nil {
		return templateResults{}, err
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
		return templateResults{}, err
	}
	return templateResults{Templates: matches[start:end], Total: len(matches)}, nil
}

func listTemplates(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("templates list", flag.ContinueOnError)
	flags.SetOutput(stderr)
	api := flags.String("api", "", "SuperMock server URL")
	page := flags.Int("page", 1, "page number starting at 1")
	limit := flags.Int("limit", 20, "maximum results per page")
	query := flags.String("query", "", "search by name, slug, description, type or tag")
	var output string
	flags.StringVar(&output, "output", "text", "text or json")
	flags.StringVar(&output, "o", "text", "alias for --output")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if err := nestedDefaults(flags, "templates", "list", "page", "limit", "query", "output"); err != nil {
		return err
	}
	if flags.NArg() != 0 || output != "text" && output != "json" {
		return errors.New("expected templates list [--query TEXT] [--page N] [--limit N] [--output text|json]")
	}
	client, err := newAdminClient(*api)
	if err != nil {
		return err
	}
	result, err := client.findTemplates(ctx, templateSearch{mcpPage: mcpPage{Page: page, Limit: limit}, Query: *query})
	if err != nil {
		return err
	}
	if output == "json" {
		return json.NewEncoder(stdout).Encode(map[string]any{"templates": result.Templates, "total": result.Total, "page": *page, "limit": *limit})
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "SLUG\tNAME\tSTUBS\tDIGEST")
	for _, entry := range result.Templates {
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\n", sourceLabel(entry.Slug), sourceLabel(entry.Name), entry.Count, sourceLabel(entry.Digest))
	}
	if err = w.Flush(); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "Showing %d of %d (page %d)\n", len(result.Templates), result.Total, *page)
	return err
}

var templateDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (c *adminClient) createFromTemplate(ctx context.Context, in templateCreate) (templateProject, error) {
	if !models.ValidTemplateSlug(in.Slug) || !templateDigest.MatchString(in.Digest) {
		return templateProject{}, errors.New("use the slug and digest from the template catalogue")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 512 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return templateProject{}, errors.New("expected a project name up to 512 bytes without control characters")
	}
	payload := map[string]string{"digest": in.Digest}
	if in.Hostname != "" {
		label := strings.ToLower(in.Hostname)
		if !models.ValidMockLabel(label) {
			return templateProject{}, errors.New("hostname must be a single DNS label")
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
	if err := c.requestWithType(ctx, "POST", path, data, "application/json", &result); err != nil {
		return templateProject{}, err
	}
	if result.ID <= 0 || result.Name != name || result.Imported == nil || *result.Imported < 0 {
		return templateProject{}, errors.New("check project list before retrying creation")
	}
	return templateProject{ID: strconv.Itoa(result.ID), Name: name, Imported: *result.Imported}, nil
}

type templateProject struct {
	ID       string `json:"id"`
	Imported int    `json:"imported"`
	Name     string `json:"name"`
}

func createTemplateProject(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("templates create", flag.ContinueOnError)
	flags.SetOutput(stderr)
	api := flags.String("api", "", "SuperMock server URL")
	var input templateCreate
	flags.StringVar(&input.Slug, "slug", "", "template identifier from templates list")
	flags.StringVar(&input.Digest, "digest", "", "exact version from templates list")
	flags.StringVar(&input.Hostname, "hostname", "", "optional single DNS label for the HTTP mock")
	var output string
	flags.StringVar(&output, "output", "text", "text or json")
	flags.StringVar(&output, "o", "text", "alias for --output")
	names, err := commandOperands(flags, args)
	if err != nil {
		return err
	}
	if err = nestedDefaults(flags, "templates", "create", "hostname", "output"); err != nil {
		return err
	}
	if len(names) != 1 || input.Slug == "" || input.Digest == "" || output != "text" && output != "json" {
		return errors.New("expected templates create NAME --slug SLUG --digest DIGEST [--hostname LABEL] [--output text|json]")
	}
	input.Name = names[0]
	client, err := newAdminClient(*api)
	if err != nil {
		return err
	}
	project, err := client.createFromTemplate(ctx, input)
	if err != nil {
		return err
	}
	if output == "json" {
		return json.NewEncoder(stdout).Encode(project)
	}
	_, err = fmt.Fprintf(stdout, "Created mock API %s (%s) with %d stubs\nHTTP base path: /projects/%s\n", project.ID, sourceLabel(project.Name), project.Imported, project.ID)
	return err
}
