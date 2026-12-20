package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlaybackGraphQL(t *testing.T)         { checkRunnerGraphQL(t, false) }
func TestRunnerExtensionsGraphQL(t *testing.T) { checkRunnerGraphQL(t, true) }

func checkRunnerGraphQL(t *testing.T, java bool) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", `services:
  shop: {type: GraphQL, port: -1}
  other: {type: REST, port: -1}
`)
	const schema = "type Query { product: Item! } type Item { id: ID! } type Mutation { create: Item! }"
	for _, name := range []string{"shop", "other"} {
		writePlayback(t, dir, name+"/schema.graphql", schema)
		writePlayback(t, dir, name+"/stub-mappings.yaml", `mappings:
  - request: {method: POST, urlPath: /override}
    response: {status: 404, body: explicit}
`)
	}
	var shop, other, admin string
	if java {
		_, routes := startExtensionFixture(t, dir)
		shop, other, admin = routes["Serving shop"], routes["Serving other"], routes["Serving Runner admin"]
	} else {
		routes := startPlayback(t, 3, "--wiremock-dir", dir, "--admin-port=-1")
		shop, other, admin = routes["shop"], routes["other"], routes["Runner admin"]
	}
	const query = `{"query":"{ item: product { __typename } }"}`
	check := func(path, body string, status int, want string) {
		t.Helper()
		got := playbackRequest(t, "POST", shop+path, body, status)
		if !strings.Contains(got, want) {
			t.Fatalf("%s got %s, expected %s", path, got, want)
		}
	}
	check("/override", query, 404, "explicit")
	check("/graphql", query, 200, `"item":{"__typename":"Item"}`)
	check("/custom", query, 200, `"__typename":"Item"`)
	check("/graphql", `{"query":"{ unknown }"}`, 400, `"errors"`)
	check("/custom", `{"query":"plain search"}`, 404, "")
	playbackRequest(t, "POST", other+"/graphql", query, 404)
	if got := playbackRequest(t, "GET", shop+"/?query=%7B__schema%7BqueryType%7Bname%7D%7D%7D", "", 200); !strings.Contains(got, `"name":"Query"`) {
		t.Fatal(got)
	}
	playbackRequest(t, "GET", shop+"/graphql?query=mutation%7Bcreate%7Bid%7D%7D", "", 405)
	reload := func(status int) string { return playbackRequest(t, "POST", admin+"/v1/serve/reload", "", status) }
	if got := reload(200); strings.Contains(got, "reloaded") {
		t.Fatal(got)
	}
	writePlayback(t, dir, "shop/schema.graphql", "type Query { brokenSecret }")
	if got := reload(500); strings.Contains(got, "brokenSecret") {
		t.Fatal(got)
	}
	check("/graphql", query, 200, `"__typename":"Item"`)
	if err := os.Remove(filepath.Join(dir, "shop", "schema.graphql")); err != nil {
		t.Fatal(err)
	}
	reload(500)
	check("/graphql", query, 200, `"__typename":"Item"`)
	writePlayback(t, dir, "shop/schema.graphql", strings.ReplaceAll(schema, "Item", "Book"))
	reload(200)
	check("/graphql", query, 200, `"__typename":"Book"`)
}

func TestPlaybackGraphQLSchemaOnlyAndLateSchema(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", `services:
  shop: {type: GraphQL, port: -1}
  late: {type: GraphQL, port: -1}
`)
	const schema = "type Query { id: ID! }"
	const query = `{"query":"{ __typename }"}`
	writePlayback(t, dir, "shop/schema.graphql", schema)
	writePlayback(t, dir, "late/stub-mappings.yaml", "mappings: []")
	routes := startPlayback(t, 3, "--wiremock-dir", dir, "--admin-port=-1")
	reload := func(code int) { playbackRequest(t, "POST", routes["Runner admin"]+"/v1/serve/reload", "", code) }
	for range 2 {
		playbackRequest(t, "POST", routes["shop"]+"/graphql", query, 200)
		playbackRequest(t, "POST", routes["late"]+"/graphql", query, 404)
		reload(200)
	}
	writePlayback(t, dir, "late/schema.graphql", schema)
	writePlayback(t, dir, "shop/stub-mappings.yaml", `mappings:
  - request: {method: POST, urlPath: /graphql}
    response: {status: 201, body: explicit}
`)
	reload(200)
	playbackRequest(t, "POST", routes["late"]+"/graphql", query, 200)
	playbackRequest(t, "POST", routes["shop"]+"/graphql", query, 201)
	if err := os.Remove(filepath.Join(dir, "shop", "stub-mappings.yaml")); err != nil {
		t.Fatal(err)
	}
	reload(500)
	playbackRequest(t, "POST", routes["shop"]+"/graphql", query, 201)
}
