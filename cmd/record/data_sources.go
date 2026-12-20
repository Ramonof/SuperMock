package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"unicode"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
)

func dataSourcesCommand(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) > 0 && (args[0] == "pull" || args[0] == "push") {
		return transferCSV(ctx, args, stdin, stdout, stderr)
	}
	if len(args) == 0 || args[0] != "list" {
		return errors.New("usage: data-sources list [options] | pull ID [options] | push ID [options]")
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
	if err := nestedDefaults(flags, "data-sources", "list", "page", "limit", "query", "output"); err != nil {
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

func transferCSV(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("data-sources "+args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	api := flags.String("api", "", "SuperMock server URL, using SUPERMOCK_TOKEN")
	var file string
	choose := func(value string) error {
		if value == "" || file != "" {
			return errors.New("expected a single nonempty filename")
		}
		file = value
		return nil
	}
	flags.Func("file", "local CSV file", choose)
	flags.Func("f", "alias for --file", choose)
	var overwrite bool
	delimiter := ','
	defaults := []string{"file"}
	if args[0] == "pull" {
		flags.BoolVar(&overwrite, "overwrite", false, "replace an existing local file")
	} else {
		defaults = append(defaults, "delimiter")
		flags.Func("delimiter", "input CSV separator (one character or tab, default comma)", func(value string) error {
			if value == "tab" {
				value = "\t"
			}
			r, n := utf8.DecodeRuneInString(value)
			if n != len(value) || r == utf8.RuneError || r == 0 || r == '"' || r == '\r' || r == '\n' {
				return errors.New("expected one CSV delimiter character or tab")
			}
			delimiter = r
			return nil
		})
	}
	ids, err := commandOperands(flags, args[1:])
	if err != nil {
		return err
	}
	if err := nestedDefaults(flags, "data-sources", args[0], defaults...); err != nil {
		return err
	}
	if len(ids) != 1 || overwrite && file == "" {
		return errors.New("expected one source ID; --overwrite requires --file")
	}
	target := sourceTarget{ID: ids[0]}
	path, err := target.path()
	if err != nil {
		return err
	}
	client, err := newAdminClient(*api)
	if err != nil {
		return err
	}
	meta, err := client.sourceMetadata(ctx, target)
	if err != nil {
		return err
	}
	if meta.Kind != "csv" {
		return errors.New("data transfer requires a CSV source")
	}
	if args[0] == "push" {
		return client.pushCSV(ctx, path, file, delimiter, stdin, stderr)
	}
	var data []byte
	if err := client.requestWithType(ctx, "GET", path+"/data", nil, "", &data); err != nil {
		return err
	}
	if len(data) == 0 {
		return errors.New("empty CSV download")
	}
	if file != "" {
		return (pullFile{path: file, body: data}).publish(overwrite)
	}
	_, err = stdout.Write(data)
	return err
}

func (c *adminClient) pushCSV(ctx context.Context, path, file string, delimiter rune, stdin io.Reader, stderr io.Writer) error {
	var data []byte
	var err error
	if file != "" {
		data, err = readExchangeFile(file, models.MaxCSVBytes)
	} else {
		if f, ok := stdin.(*os.File); ok {
			if info, e := f.Stat(); e == nil && info.Mode()&os.ModeCharDevice != 0 {
				fmt.Fprintln(stderr, "Enter CSV including the header, then finish with EOF (Ctrl+D or Ctrl+Z and Enter on Windows).")
			}
		}
		data, err = io.ReadAll(io.LimitReader(stdin, models.MaxCSVBytes+1))
	}
	if err != nil {
		return err
	}
	contents := string(data)
	if delimiter != ',' {
		contents, err = normalizeDelimitedCSV(contents, delimiter)
		if err != nil {
			return err
		}
	}
	if _, err := models.ParseCSVTable(contents); err != nil {
		return err
	}
	body, err := json.Marshal(models.CSVSourceChange{Contents: &contents})
	if err != nil {
		return err
	}
	return c.requestWithType(ctx, "PUT", path, body, "application/json", nil)
}

// Preserve the original bytes for ordinary comma-separated uploads.
// Only convert a nonstandard input dialect, including its quoted fields.
func normalizeDelimitedCSV(raw string, delimiter rune) (string, error) {
	if len(raw) > models.MaxCSVBytes || !utf8.ValidString(raw) {
		return "", errors.New("expected UTF-8 CSV input up to 2 MiB")
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(raw, "\uFEFF")))
	reader.Comma = delimiter
	reader.ReuseRecord = true
	var out strings.Builder
	writer := csv.NewWriter(&out)
	for records := 0; ; records++ {
		fields, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		if records > 10000 || len(fields) > 128 {
			return "", errors.New("CSV exceeds 10000 rows or 128 columns")
		}
		if len(fields) == 1 && fields[0] == "" {
			// encoding/csv skips blank lines on the next read.
			writer.Flush()
			out.WriteString("\"\"\n")
		} else if err = writer.Write(fields); err != nil {
			return "", err
		}
		if out.Len() > models.MaxCSVBytes {
			return "", errors.New("normalized CSV exceeds 2 MiB")
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return "", err
	}
	return out.String(), nil
}
