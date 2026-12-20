package main

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const localCSVManifest = `services:
  shop: {port: -1}
  other: {port: -1}
data_sources:
  stock:
    name: Stock
    type: CSV
    cloud_id: cloudStock
    columns:
      - {name: sku, type: STRING}
      - {name: qty, type: INTEGER}
      - {name: price, type: DECIMAL}
      - {name: note, type: STRING}
  missing:
    name: Missing
    type: CSV
    columns: [{name: sku, type: STRING}]
  remote:
    name: External
    type: DATABASE
`

func csvPlaybackBundle(ref string) string {
	return fmt.Sprintf(`mappings:
  - request:
      method: GET
      urlPath: /stock
      customMatcher:
        name: data-exists
        parameters: {id: %s, query: "sku = '{{request.query.sku}}' AND qty > 2"}
    response:
      headers: {Content-Type: application/json}
      body: '{{{data.items}}}'
      transformers: [response-template]
  - request: {method: GET, urlPath: /missing, customMatcher: {name: data-exists, parameters: {id: missing}}}
    response: {body: missing}
  - request: {method: GET, urlPath: /unknown, customMatcher: {name: data-exists, parameters: {id: unknown}}}
    response: {body: unknown}
  - request: {method: GET, urlPath: /remote, customMatcher: {name: data-exists, parameters: {id: remote}}}
    response: {body: remote}
  - request: {method: GET, urlPath: /optional, customMatcher: {name: data-exists, parameters: {id: stock, matcherEnabled: false, query: "sku = '{{request.query.sku}}'"}}}
    response: {body: '{{{data.items}}}', transformers: [response-template]}
  - request: {method: GET, urlPath: /optional-missing, customMatcher: {name: data-exists, parameters: {id: missing, matcherEnabled: false}}}
    response: {body: invalid}
  - request: {method: GET, urlPath: /ping}
    response: {body: ok}
`, ref)
}

func setupLocalCSV(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", localCSVManifest)
	writePlayback(t, dir, "shop/stub-mappings.yaml", csvPlaybackBundle("stock"))
	writePlayback(t, dir, "other/stub-mappings.yaml", csvPlaybackBundle("cloudStock"))
	writePlayback(t, dir, "data-sources/stock.csv", "\uFEFFsku,qty,price,note\r\nbox,12,7.25\r\nsmall,2,3,none\r\n")
	return dir
}

func TestPlaybackCSVReferencesAndTypedRows(t *testing.T) {
	dir := setupLocalCSV(t)
	urls := startPlayback(t, 2, "--wiremock-dir", dir)
	for _, id := range []string{"shop", "other"} {
		base := urls[id]
		checkOptionalCSV(t, base)
		got := playbackRequest(t, "GET", base+"/stock?sku=box", "", 200)
		if got != `[{"note":"","price":7.25,"qty":12,"sku":"box"}]` {
			t.Fatal(id, got)
		}
		for _, path := range []string{"/stock?sku=small", "/missing", "/unknown", "/remote"} {
			playbackRequest(t, "GET", base+path, "", 404)
		}
		playbackRequest(t, "GET", base+"/ping", "", 200)
	}
}

func TestPlaybackCSVFileErrorsAreIsolated(t *testing.T) {
	dir := setupLocalCSV(t)
	config := filepath.Join(dir, "wiremock.yaml")
	manifest, err := loadRecorderManifest(config, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		"qty,sku,price,note\n12,box,7,ok\n",
		"sku,qty,price,note\nbox,secret-value,7,ok\n",
		"sku,qty,price,note\nbox,1,2,ok,extra\n",
		"sku,qty,price,note\nbox,1,,ok\n",
		"sku,qty,price,note\nbox,1\n",
	} {
		writePlayback(t, dir, "data-sources/stock.csv", invalid)
		var warnings bytes.Buffer
		c, err := loadPlaybackSources(config, manifest.DataSources, log.New(&warnings, "", 0))
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := c.byID["stock"](); ok || !strings.Contains(warnings.String(), "Stock") || strings.Contains(warnings.String(), "secret-value") {
			t.Fatal(warnings.String())
		}
	}
	urls := startPlayback(t, 2, "--wiremock-dir", dir)
	playbackRequest(t, "GET", urls["shop"]+"/stock?sku=box", "", 404)
	playbackRequest(t, "GET", urls["shop"]+"/ping", "", 200)
}

func TestPlaybackCSVManifestAndLookupPriority(t *testing.T) {
	dir := setupLocalCSV(t)
	file := filepath.Join(dir, "wiremock.yaml")
	manifest, err := loadRecorderManifest(file, "")
	if err != nil {
		t.Fatal(err)
	}
	logger := log.New(io.Discard, "", 0)
	for _, bad := range []localSourceSpec{
		{Type: "CSV"}, {Name: "bad", Type: "OTHER"},
		{Name: "bad", Type: "CSV", File: "../secret.csv", Columns: []localColumn{{Name: "n", Type: "STRING"}}},
		{Name: "bad", Type: "CSV", Columns: []localColumn{{Name: "n", Type: "UNKNOWN"}}},
		{Name: "bad", Type: "CSV", Columns: []localColumn{{Name: "n", Type: "INTEGER"}, {Name: "N", Type: "STRING"}}},
	} {
		if _, err := loadPlaybackSources(file, map[string]localSourceSpec{"bad": bad}, logger); err == nil {
			t.Fatal(bad)
		}
	}
	manifest.DataSources["cloudStock"] = localSourceSpec{Name: "Local", Type: "CSV", File: "item.csv", Columns: []localColumn{{Name: "sku", Type: "STRING"}}}
	writePlayback(t, dir, "item.csv", "sku\nlocal\n")
	catalog, err := loadPlaybackSources(file, manifest.DataSources, logger)
	if err != nil {
		t.Fatal(err)
	}
	table, ok := catalog.byID["cloudStock"]()
	if !ok || len(table.Rows) != 1 || table.Rows[0][0] != "local" {
		t.Fatal(table)
	}
}

func TestPlaybackCSVWatchPreservesScenarioAndAliases(t *testing.T) {
	dir := setupLocalCSV(t)
	writePlayback(t, dir, "shop/stub-mappings.yaml", csvPlaybackBundle("stock")+strings.TrimPrefix(playbackYAML, "mappings:\n"))
	urls := startPlayback(t, 2, "--wiremock-dir", dir, "--watch")
	cart := urls["shop"] + "/cart"
	playbackRequest(t, "POST", cart, "apple", 202)
	writePlayback(t, dir, "data-sources/stock.csv", "sku,qty,price,note\nbox,35,2,new\n")
	const want = `[{"note":"new","price":2,"qty":35,"sku":"box"}]`
	for until := time.Now().Add(4 * time.Second); ; {
		if got := playbackRequest(t, "GET", urls["shop"]+"/stock?sku=box", "", 200); got == want {
			break
		} else if time.Now().After(until) {
			t.Fatal(got)
		}
		time.Sleep(25 * time.Millisecond)
	}
	if got := playbackRequest(t, "GET", urls["other"]+"/stock?sku=box", "", 200); got != want {
		t.Fatal(got)
	}
	playbackRequest(t, "GET", cart, "", 200)
}

func TestPlaybackCSVRefreshRetainsGoodRowsAndRecovers(t *testing.T) {
	dir := setupLocalCSV(t)
	file := filepath.Join(dir, "wiremock.yaml")
	manifest, err := loadRecorderManifest(file, "")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)
	catalog, err := loadPlaybackSources(file, manifest.DataSources, logger)
	if err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	warnings := make(map[*localCSV]string)
	refresh := func() { catalog.refresh(logger, warnings) }
	check := func(qty string) {
		t.Helper()
		table, ok := catalog.byID["cloudStock"]()
		if !ok || len(table.Rows) == 0 || table.Rows[0][1] != qty {
			t.Fatal(table)
		}
	}
	writePlayback(t, dir, "data-sources/stock.csv", "sku,qty,price,note\nbox,broken,7,test\n")
	refresh()
	refresh()
	if strings.Count(buf.String(), `"Stock"`) != 1 {
		t.Fatal(buf.String())
	}
	check("12")
	if err := os.Remove(filepath.Join(dir, "data-sources/stock.csv")); err != nil {
		t.Fatal(err)
	}
	refresh()
	check("12")
	writePlayback(t, dir, "data-sources/stock.csv", "sku,qty,price,note\nbox,9,7,test\n")
	writePlayback(t, dir, "data-sources/missing.csv", "sku\nbox\n")
	group := playbackGroup{catalog: catalog, logger: logger}
	group.reload()
	check("12")
	refresh()
	check("9")
	if _, ok := catalog.byID["missing"](); !ok || len(warnings) != 0 {
		t.Fatal(buf.String())
	}
}

func TestPlaybackCSVLocalizedDates(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", `services:
  dates: {port: -1}
data_sources:
  schedule:
    name: Schedule
    type: CSV
    columns: [{name: due, type: DATE, format: d MMMM yyyy, locale: ru_RU}]
`)
	writePlayback(t, dir, "data-sources/schedule.csv", "due\n1 марта 2024\n30 января 2024\n29 февраля 2024\n")
	writePlayback(t, dir, "dates/stub-mappings.yaml", `mappings:
  - request:
      method: GET
      urlPath: /dates
      customMatcher:
        name: data-exists
        parameters: {id: schedule, query: "due >= '29 февраля 2024' ORDER BY due"}
    response:
      headers: {Content-Type: application/json}
      body: '{{{data.items}}}'
      transformers: [response-template]
`)
	base := startPlayback(t, 1, "--wiremock-dir", dir)["dates"]
	if got := playbackRequest(t, "GET", base+"/dates", "", 200); got != `[{"due":"29 февраля 2024"},{"due":"1 марта 2024"}]` {
		t.Fatal(got)
	}
}

func checkOptionalCSV(t *testing.T, base string) {
	t.Helper()
	if got := playbackRequest(t, "GET", base+"/optional?sku=absent", "", 200); got != "[]" {
		t.Fatal(got)
	}
	if got := playbackRequest(t, "GET", base+"/optional?sku=box", "", 200); !strings.Contains(got, `"sku":"box"`) {
		t.Fatal(got)
	}
	playbackRequest(t, "GET", base+"/optional-missing", "", 404)
}

func TestPlaybackCSVReportsUpdatedServices(t *testing.T) {
	dir := setupLocalCSV(t)
	cfg, err := parsePlayback([]string{"--wiremock-dir", dir, "--watch"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	plan, err := preparePlayback(cfg, &output)
	if err != nil {
		t.Fatal(err)
	}
	group := plan.group
	refresh := func(qty, want string) {
		t.Helper()
		output.Reset()
		writePlayback(t, dir, "data-sources/stock.csv", "sku,qty,price,note\nbox,"+qty+",2,new\n")
		group.catalog.refresh(group.logger, make(map[*localCSV]string), group.services...)
		if !strings.Contains(output.String(), `Reloaded data source "Stock" (1 row), updated `+want+"\n") {
			t.Fatalf("want %s, got %s", want, output.String())
		}
	}
	// Repeated references and both aliases in one service count only once.
	refresh("5", "2 services")
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: [")
	if _, code := group.reload(); code != 500 {
		t.Fatal(code)
	}
	refresh("6", "2 services")
	writePlayback(t, dir, "shop/stub-mappings.yaml", "mappings: []")
	writePlayback(t, dir, "other/stub-mappings.yaml", strings.ReplaceAll(csvPlaybackBundle("cloudStock"), "id: stock", "id: cloudStock"))
	if _, code := group.reload(); code != 200 {
		t.Fatal(code)
	}
	refresh("7", "1 service")
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	if _, code := group.reload(); code != 200 {
		t.Fatal(code)
	}
	refresh("8", "0 services")
}

func TestPlaybackCSVShadowedAliasDoesNotCount(t *testing.T) {
	dir := setupLocalCSV(t)
	writePlayback(t, dir, "wiremock.yaml", localCSVManifest+"  cloudStock: {name: Different, type: DATABASE}\n")
	writePlayback(t, dir, "other/stub-mappings.yaml", strings.ReplaceAll(csvPlaybackBundle("cloudStock"), "id: stock", "id: cloudStock"))
	cfg, err := parsePlayback([]string{"--wiremock-dir", dir, "--watch"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	plan, err := preparePlayback(cfg, &output)
	if err != nil {
		t.Fatal(err)
	}
	group := plan.group
	writePlayback(t, dir, "data-sources/stock.csv", "sku,qty,price,note\nbox,9,2,new\n")
	group.catalog.refresh(group.logger, make(map[*localCSV]string), group.services...)
	if !strings.Contains(output.String(), "updated 1 service\n") {
		t.Fatal(output.String())
	}
}
