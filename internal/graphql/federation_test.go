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

func TestSubgraphCostMetadata(t *testing.T) {
	const doc = `extend schema @link(url:"https://specs.apollo.dev/federation/v2.9", import:["@key", {name:"@cost",as:"@weight"}, "@listSize"])
 type Query { products(first:Int @weight(weight:1)): [Product!]! @listSize(slicingArguments:["first"], requireOneSlicingArgument:false) }
 type Product @key(fields:"sku") @weight(weight:3){sku:ID! title:String @weight(weight:2)}
 `
	for _, source := range []string{doc, strings.Replace(doc, "v2.9", "v2.10", 1),
		`extend schema @link(url:"https://specs.apollo.dev/federation/v2.9",as:"fed")
 type Query { items: [Int] @fed__listSize(assumedSize:8) @fed__cost(weight:2) }`} {
		schema, err := CompileProjectSchema(source, true)
		if err != nil {
			t.Fatal(err)
		}
		result, err := Generate(schema, httptest.NewRequest("POST", "/", nil), []byte(`{"query":"{ _service { sdl } }"}`), nil)
		if err != nil || result["_service"].(map[string]any)["sdl"] != source {
			t.Fatal(err, result)
		}
	}
	for _, bad := range []string{
		strings.Replace(doc, "v2.9", "v2.8", 1), strings.Replace(doc, "(weight:1)", "", 1),
		strings.Replace(doc, "@weight(weight:3)", "@listSize(assumedSize:1)", 1),
		strings.Replace(doc, "@weight(weight:3)", "@cost(weight:3)", 1),
		`type Query { items:[Int] @listSize(assumedSize:3) }`,
		`extend schema @link(url:"https://specs.apollo.dev/federation/v2.8") type Query{items:[Int] @federation__cost(weight:1)}`,
	} {
		if _, err := CompileProjectSchema(bad, true); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if _, err := CompileSchema(doc); err == nil {
		t.Error("accepted subgraph metadata in ordinary GraphQL mode")
	}
}

func TestSubgraphImportWithoutAlias(t *testing.T) {
	const doc = `extend schema @link(url:"https://specs.apollo.dev/federation/v2.9", import:[{name:"@key"},{name:"@cost"}])
 type Product @key(fields:"sku") @cost(weight:2) {sku: ID!}`
	schema, err := CompileProjectSchema(doc, true)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/", nil)
	got, err := Generate(schema, r, []byte(`{"query":"{_entities(representations:[{__typename:\"Product\",sku:\"A\"}]){... on Product{sku}}}"}`), nil)
	if err != nil || !reflect.DeepEqual(got["_entities"], []any{map[string]any{"sku": "A"}}) {
		t.Fatal(got, err)
	}
	for _, bad := range []string{`{as:"@key"}`, `{name:"@key",as:null}`, `{name:"@key",as:42}`, `{name:"@key",as:""}`, `{name:"@key",as:"key"}`, `{name:"@key"},"@key"`} {
		if _, err := CompileProjectSchema(strings.Replace(doc, `{name:"@key"}`, bad, 1), true); err == nil {
			t.Errorf("accepted import %s", bad)
		}
	}
}

func TestSubgraphAuthorizationMetadata(t *testing.T) {
	const source = `extend schema @link(url:"https://specs.apollo.dev/federation/v2.6", as:"fed", import:["@key","@authenticated",{name:"@requiresScopes",as:"@allow"}])
 type Query { item: Item @allow(scopes:[["read","listed"],["all"]]) }
 type Item @key(fields:"id") @authenticated { id:ID! name:String @fed__policy(policies:[["visible"]]) }`
	for _, doc := range []string{source, strings.Replace(source, "v2.6", "v2.9", 1)} {
		schema, err := CompileProjectSchema(doc, true)
		if err != nil {
			t.Fatal(err)
		}
		if got := schema.Directives["allow"].Arguments.ForName("scopes").Type.String(); got != "[[fed__Scope!]!]!" {
			t.Fatalf("scope type = %s", got)
		}
		if got := schema.Directives["fed__policy"].Arguments.ForName("policies").Type.String(); got != "[[fed__Policy!]!]!" {
			t.Fatalf("policy type = %s", got)
		}
		got, err := Generate(schema, httptest.NewRequest("POST", "/", nil), []byte(`{"query":"{_service{sdl} _entities(representations:[{__typename:\"Item\",id:\"A\"}]){... on Item{id}}}"}`), nil)
		if err != nil || got["_service"].(map[string]any)["sdl"] != doc || !reflect.DeepEqual(got["_entities"], []any{map[string]any{"id": "A"}}) {
			t.Fatal(got, err)
		}
	}
	const first = `extend schema @link(url:"https://specs.apollo.dev/federation/v2.5", import:["@authenticated","@requiresScopes",{name:"Scope",as:"Access"}])
 type Query @authenticated { id:ID @requiresScopes(scopes:[["read"]]) }`
	schema, err := CompileProjectSchema(first, true)
	if err != nil || schema.Types["Access"] == nil || schema.Directives["requiresScopes"].Arguments[0].Type.String() != "[[Access!]!]!" {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(source, "v2.6", "v2.5", 1), strings.Replace(first, "v2.5", "v2.4", 1),
		strings.Replace(first, `"Scope"`, `"@Scope"`, 1), strings.Replace(first, `"Access"`, `"@read"`, 1),
		strings.Replace(first, `[["read"]]`, `[[null]]`, 1), strings.Replace(first, `[["read"]]`, `[[42]]`, 1),
		strings.Replace(first, `[["read"]]`, `null`, 1), strings.Replace(first, `@authenticated {`, `@authenticated(reason:"no") {`, 1),
		strings.Replace(first, `type Query @authenticated`, `type Query @authenticated @authenticated`, 1),
		`type Query @authenticated {hello:String}`,
		`extend schema @link(url:"https://specs.apollo.dev/federation/v2.9") interface I {id:ID @federation__authenticated} type Query {x:I}`,
	} {
		if _, err := CompileProjectSchema(bad, true); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if _, err := CompileSchema(source); err == nil {
		t.Error("authorization metadata enabled outside federation")
	}
}

func TestSubgraphFieldSetNames(t *testing.T) {
	for _, tc := range []struct{ link, prefix, scalar string }{
		{"", "", "_FieldSet"},
		{`@link(url:"https://specs.apollo.dev/federation/v2.0")`, "federation__", "federation__FieldSet"},
		{`@link(url:"https://specs.apollo.dev/federation/v2.3", as:"fed")`, "fed__", "fed__FieldSet"},
		{`@link(url:"https://specs.apollo.dev/federation/v2.3", import:["@key","@provides","@requires","FieldSet"])`, "", "FieldSet"},
		{`@link(url:"https://specs.apollo.dev/federation/v2.9", import:[{name:"FieldSet",as:"Selection"}])`, "federation__", "Selection"},
	} {
		t.Run(tc.scalar, func(t *testing.T) {
			doc := "type Product @" + tc.prefix + `key(fields:"id"){id:ID!}`
			if tc.link != "" {
				doc = "extend schema " + tc.link + "\n" + doc
			}
			schema, err := CompileProjectSchema(doc, true)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"key", "provides", "requires"} {
				arg := schema.Directives[tc.prefix+name].Arguments.ForName("fields")
				if got := arg.Type.String(); got != tc.scalar+"!" {
					t.Errorf("@%s fields type = %s, want %s!", name, got, tc.scalar)
				}
			}
			if tc.link != "" && schema.Types["_FieldSet"] != nil {
				t.Error("unexpected legacy scalar")
			}
			query := `{_entities(representations:[{__typename:"Product",id:42}]){... on Product{id}} _service{sdl}}`
			body, _ := json.Marshal(map[string]string{"query": query})
			got, err := Generate(schema, httptest.NewRequest("POST", "/", nil), body, nil)
			if err != nil || !reflect.DeepEqual(got["_entities"], []any{map[string]any{"id": "42"}}) || got["_service"].(map[string]any)["sdl"] != doc {
				t.Fatal(got, err)
			}
		})
	}
	for _, imp := range []string{`"@FieldSet"`, `{name:"FieldSet",as:"@set"}`, `"FieldSet","FieldSet"`, `{name:"FieldSet",as:"Scope"},"Scope"`} {
		if _, err := CompileProjectSchema(`extend schema @link(url:"https://specs.apollo.dev/federation/v2.9", import:[`+imp+`]) type Query {ok:Boolean}`, true); err == nil {
			t.Errorf("accepted %s", imp)
		}
	}
}
