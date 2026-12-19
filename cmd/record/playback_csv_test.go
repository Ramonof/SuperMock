package main

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"strings"
	"testing"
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
