package main

import "testing"

func TestPlaybackCSVHeaderCase(t *testing.T)         { checkCSVHeaderCase(t, false) }
func TestRunnerExtensionsCSVHeaderCase(t *testing.T) { checkCSVHeaderCase(t, true) }

func checkCSVHeaderCase(t *testing.T, java bool) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", `services:
  shop: {port: -1}
  other: {port: -1}
data_sources:
  stock:
    name: Inventory
    type: CSV
    columns:
      - {name: SKU, type: STRING}
      - {name: "Units Sold", type: INTEGER}
      - {name: "2024 Value", type: INTEGER}
      - {name: "Sold At", type: DATE}
`)
	writePlayback(t, dir, "data-sources/stock.csv", "SKU,Units Sold,2024 Value,Sold At\nTea,3,12,2024-02-29\nMilk,1,9,2024-04-10\n")
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	writePlayback(t, dir, "shop/stub-mappings.yaml", `mappings:
  - request:
      method: GET
      urlPath: /items
      customMatcher:
        name: data-exists
        parameters:
          id: stock
          query: 'EXTRACT(YEAR FROM "Sold At") = 2024 AND "2024 Value" > "Units Sold" AND CHAR_LENGTH(sKu)>0 ORDER BY "Units Sold" DESC'
    response:
      body: '{{#each data.items}}{{SKU}};{{/each}}'
      transformers: [response-template]
  - request:
      method: GET
      urlPath: /bits
      customMatcher: {name: data-exists, parameters: {id: stock, query: 'BIT_LENGTH("SKU") = {{request.query.bits}}'}}
    response: {body: '{{data.items.0.SKU}}', transformers: [response-template]}
  - request:
      method: GET
      urlPath: /wrong
      customMatcher: {name: data-exists, parameters: {id: stock, query: '"sku" IS NOT NULL'}}
    response: {body: wrong}
  - request:
      method: GET
      urlPath: /exact
      customMatcher: {name: data-exists, parameters: {id: stock, query: 'LOWER("SKU") = LOWER({{request.query.sku}})'}}
    response: {body: '{{data.items.0.SKU}}', transformers: [response-template]}
`)
	var base string
	if java {
		_, routes := startExtensionFixture(t, dir)
		base = routes["Serving shop"]
	} else {
		base = startPlayback(t, 2, "--wiremock-dir", dir)["shop"]
	}
	if got := playbackRequest(t, "GET", base+"/items", "", 200); got != "Tea;Milk;" {
		t.Fatal(got)
	}
	if got := playbackRequest(t, "GET", base+"/exact?sku=milk", "", 200); got != "Milk" {
		t.Fatal(got)
	}
	if got := playbackRequest(t, "GET", base+"/bits?bits=24", "", 200); got != "Tea" {
		t.Fatal(got)
	}
	playbackRequest(t, "GET", base+"/bits?bits=3", "", 404)
	playbackRequest(t, "GET", base+"/wrong", "", 404)
}
