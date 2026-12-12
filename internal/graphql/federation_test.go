package graphql

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestSubgraphDiscoveryAndRepresentations(t *testing.T) {
	const doc = `extend schema @link(url:"https://specs.apollo.dev/federation/v2.3", import:[{name:"@key",as:"@identity"}])
        type Shop { id: ID! }
        type Product @identity(fields:"sku shop { id }") @identity(fields:"upc") { sku:ID upc:ID shop:Shop title:String }
        type User @identity(fields:"id",resolvable:false){id:ID!}`
	schema, err := CompileProjectSchema(doc, true)
	if err != nil {
		t.Fatal(err)
	}
	const query = `query Lookup($items:[_Any!]!){ service:_service { source:sdl } hits:_entities(representations:$items){kind:__typename ... on Product { code:sku shop { key:id } title }} }`
	reps := []any{map[string]any{"__typename": "Product", "sku": "A", "shop": map[string]any{"id": "S"}}, map[string]any{"__typename": "Product", "upc": "B", "sku": "C", "shop": nil}, map[string]any{"__typename": "Product", "sku": "incomplete"}, map[string]any{"__typename": "User", "id": "U"}}
	body, _ := json.Marshal(map[string]any{"query": query, "variables": map[string]any{"items": reps}})
	r := httptest.NewRequest("POST", "/", nil)
	settings, _ := CompileGeneration([]byte(`{"string":{"fixed":"mock title"}}`))
	got, err := Generate(schema, r, body, settings)
	if err != nil {
		t.Fatal(err)
	}
	want := []any{map[string]any{"kind": "Product", "code": "A", "shop": map[string]any{"key": "S"}, "title": "mock title"}, map[string]any{"kind": "Product", "code": "C", "shop": nil, "title": "mock title"}, nil, nil}
	if !reflect.DeepEqual(got["hits"], want) || got["service"].(map[string]any)["source"] != doc {
		t.Fatalf("response = %#v", got)
	}
	wire, _ := json.Marshal(map[string]any{"data": got})
	operation, err := Prepare(schema, r, body)
	if err != nil {
		t.Fatal(err)
	}
	if err := operation.ValidateResponse(context.Background(), wire); err != nil {
		t.Fatal(err)
	}
	if schema.Types["_Entity"].Types[0] != "Product" || len(schema.Types["_Entity"].Types) != 1 {
		t.Fatal(schema.Types["_Entity"])
	}
}

func TestSubgraphSchemaModes(t *testing.T) {
	for _, d := range []string{`type Query { hello:String }`, `schema {query:Root} type Root { hello:String }`, `type Ref @key(fields:"id",resolvable:false){id:ID}`} {
		s, err := CompileProjectSchema(d, true)
		if err != nil || s.Query.Fields.ForName("_service") == nil || s.Query.Fields.ForName("_entities") != nil || s.Types["_Entity"] != nil {
			t.Fatal(d, err)
		}
	}
	if s, err := CompileSchema("type Query { hello:String }"); err != nil || s.Query.Fields.ForName("_service") != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"# no types", `type Ref @key(fields:"typo"){id:ID}`, `type Ref @key(fields:"typo",resolvable:false){id:ID}`, `type Ref @key(fields:"...Bad"){id:ID}`, `type Query{_service:Int}`} {
		if _, err := CompileProjectSchema(d, true); err == nil {
			t.Fatalf("accepted %s", d)
		}
	}
}

func TestSubgraphInlineRepresentationKeys(t *testing.T) {
	schema, err := CompileProjectSchema(`extend type Review @key(fields:"id"){id:ID!}`, true)
	if err != nil {
		t.Fatal(err)
	}
	query := `{_entities(representations:[{__typename:"Review",id:42},{__typename:"Review",id:false}]){... on Review{id}}}`
	body, _ := json.Marshal(map[string]string{"query": query})
	got, err := Generate(schema, httptest.NewRequest("POST", "/", nil), body, nil)
	want := []any{map[string]any{"id": "42"}, nil}
	if err != nil || !reflect.DeepEqual(got["_entities"], want) {
		t.Fatal(got, err)
	}
}

func TestDiscoverLargeSubgraph(t *testing.T) {
	doc := "#" + strings.Repeat("<", 180000) + "\ntype Query{ name:String }"
	schema, err := CompileProjectSchema(doc, true)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/", nil)
	body := []byte(`{"query":"{_service{sdl}}"}`)
	got, err := Generate(schema, r, body, nil)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"data": got})
	if len(payload) <= 1<<20 || len(payload) > schema.ResponseLimit() {
		t.Fatal(len(payload), schema.ResponseLimit())
	}
	op, err := Prepare(schema, r, body)
	if err != nil {
		t.Fatal(err)
	}
	if err := op.ValidateResponse(context.Background(), payload); err != nil {
		t.Fatal(err)
	}
}
