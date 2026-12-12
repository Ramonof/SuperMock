package graphql

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

const catalogSDL = `
schema { query: Catalog mutation: Update }
interface Item { id: ID! }
enum Status { NEW OLD @deprecated(reason: "retired") }
type Book implements Item { id: ID!, title: String!, status: Status!, pages: Int!, score: Float, next: [Book!]! }
union Result = Book
input Filter { status: Status, count: Int! = 1 }
type Catalog { item: Item, results(filter:Filter): [Result!]!, books: [Book!]!, old: String @deprecated }
type Update { rename(id: ID!): Book! }
`

func TestGeneratedOperation(t *testing.T) {
	schema, err := CompileSchema(catalogSDL)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/graphql", nil)
	q := `query Unused{old} query Pick($omit:Boolean!,$filter:Filter){ hits:results(filter:$filter){... on Book{...Info title @skip(if:$omit)}} hits:results(filter:$filter){__typename} item{ id ... on Book{score}} } fragment Info on Book { id pages status }`
	body, _ := json.Marshal(map[string]any{"query": q, "operationName": "Pick", "variables": map[string]any{"omit": true, "filter": map[string]any{"status": "NEW"}}})
	data, err := Generate(schema, r, body, nil)
	if err != nil {
		t.Fatal(err)
	}
	hits := data["hits"].([]any)
	if len(hits) != 3 {
		t.Fatal(data)
	}
	for _, item := range hits {
		book := item.(map[string]any)
		if len(book) != 4 || book["__typename"] != "Book" || book["id"] == "" || book["pages"] == nil || (book["status"] != "NEW" && book["status"] != "OLD") {
			t.Fatal(book)
		}
	}
	next, err := Generate(schema, r, body, nil)
	if err != nil || data["item"].(map[string]any)["id"] == next["item"].(map[string]any)["id"] {
		t.Fatal(next, err)
	}
	for _, bad := range []string{
		`{"query":"{ notDeclared }"}`, `{"query":"query A{old} query B{old}"}`,
		`{"query":"query($f:Filter){results(filter:$f){__typename}}","variables":{"f":{"status":"new"}}}`,
		`{"query":"query($f:Filter){results(filter:$f){__typename}}","variables":{"f":{"count":2147483648}}}`,
		`{"query":"query($f:Filter){results(filter:$f){__typename}}","variables":{"f":{"count":1.000000000000000000001}}}`,
		`{"query":"{item{...Cycle}} fragment Cycle on Item{...Cycle}"}`,
	} {
		if _, err := Generate(schema, r, []byte(bad), nil); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	deep := `{books{` + strings.Repeat("next{", 12) + "id" + strings.Repeat("}", 12) + "}}"
	b, _ := json.Marshal(map[string]string{"query": deep})
	if _, err := Generate(schema, r, b, nil); err == nil {
		t.Fatal("unbounded response")
	}
}

func TestGeneratedIntrospection(t *testing.T) {
	schema, err := CompileSchema(catalogSDL)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/graphql", nil)
	const query = `query($n:String!){ __schema { queryType { name } mutationType { name } subscriptionType { name } directives {name locations args{name}} }
	fields:__type(name:$n){kind fields { name type {kind ofType { kind ofType {kind ofType {name}}}} }}
	missing:__type(name:"Unknown"){name} statuses:__type(name:"Status"){all:enumValues(includeDeprecated:true){name deprecationReason} current:enumValues{name}}
	search:__type(name:"Filter"){inputFields{name defaultValue}} }`
	b, _ := json.Marshal(map[string]any{"query": query, "variables": map[string]string{"n": "Catalog"}})
	data, err := Generate(schema, r, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := data["__schema"].(map[string]any)
	if s["queryType"].(map[string]any)["name"] != "Catalog" || s["mutationType"].(map[string]any)["name"] != "Update" || s["subscriptionType"] != nil || data["missing"] != nil {
		t.Fatal(data)
	}
	enums := data["statuses"].(map[string]any)
	if len(enums["current"].([]any)) != 1 || enums["all"].([]any)[1].(map[string]any)["deprecationReason"] != "retired" {
		t.Fatal(enums)
	}
	fields := data["fields"].(map[string]any)["fields"].([]any)
	if len(fields) != 3 {
		t.Fatal(fields)
	}
	for _, field := range fields {
		f := field.(map[string]any)
		if f["name"] == "books" {
			typ := f["type"].(map[string]any)
			for _, kind := range []string{"NON_NULL", "LIST", "NON_NULL"} {
				if typ["kind"] != kind {
					t.Fatal(f)
				}
				typ = typ["ofType"].(map[string]any)
			}
			if typ["name"] != "Book" {
				t.Fatal(f)
			}
		}
	}
}
