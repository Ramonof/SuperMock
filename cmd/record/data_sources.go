package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"unicode"
)

func dataSourcesCommand(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "list" {
		return errors.New("usage: data-sources list [options]")
	}
	flags := flag.NewFlagSet("data-sources list", flag.ContinueOnError)
	flags.SetOutput(stderr)
	api := flags.String("api", "", "SuperMock server URL, using SUPERMOCK_TOKEN")
	page := flags.Int("page", 1, "page number, starting at 1")
	limit := flags.Int("limit", 20, "results per page (1 to 100)")
	query := flags.String("query", "", "filter by source name")
	var output string
	flags.StringVar(&output, "output", "text", "text or json")
	flags.StringVar(&output, "o", "text", "alias for --output")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 || output != "text" && output != "json" {
		return errors.New("expected data-sources list with --output text or json")
	}
	client, err := newAdminClient(*api)
	if err != nil {
		return err
	}
	result, err := client.findSources(ctx, sourceSearch{Q: *query, Page: page, Limit: limit})
	if err != nil {
		return err
	}
	if output == "json" {
		return json.NewEncoder(stdout).Encode(result)
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tTYPE")
	for _, entry := range result.Sources {
		fmt.Fprintf(w, "%s\t%s\t%s\n", entry["id"], sourceLabel(entry["name"]), sourceLabel(entry["type"]))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	m := result.Meta
	_, err = fmt.Fprintf(stdout, "Showing %d-%d of %d (page %d of %d)\n", m["start"], m["end"], m["total"], m["page"], m["totalPages"])
	return err
}

func sourceLabel(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}
