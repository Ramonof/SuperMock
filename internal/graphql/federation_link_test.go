package graphql

import (
	"net/http/httptest"
	"testing"
)

func TestSubgraphExplicitLink(t *testing.T) {
	const federation = `@link(url:"https://specs.apollo.dev/federation/v2.3",import:["@key","FieldSet"])`
	for _, tc := range []struct{ link, purpose, importType string }{
		{`@link(url:"https://specs.apollo.dev/link/v1.0")`, "link__Purpose", "link__Import"},
		{`@link(url:"https://specs.apollo.dev/link/v1.0/",import:["@link","Purpose",{name:"Import",as:"Element"}])`, "Purpose", "Element"},
		{`@link(url:"https://specs.apollo.dev/link/v1.0",as:"spec",import:["@link",{name:"Purpose",as:"Usage"}])`, "Usage", "spec__Import"},
	} {
		for _, links := range []string{tc.link + " " + federation, federation + " " + tc.link} {
			doc := "schema " + links + ` {query:Store} type Store{product:Product} type Product @key(fields:"sku"){sku:ID!}`
			schema, err := CompileProjectSchema(doc, true)
			if err != nil {
				t.Fatal(err)
			}
			args := schema.Directives["link"].Arguments
			if args.ForName("for").Type.String() != tc.purpose || args.ForName("import").Type.String() != "["+tc.importType+"]" {
				t.Fatal("wrong @link signature", tc)
			}
			result, err := Generate(schema, httptest.NewRequest("POST", "/", nil), []byte(`{"query":"{_service{sdl} _entities(representations:[{__typename:\"Product\",sku:\"SKU-1\"}]){... on Product{sku}}}"}`), nil)
			if err != nil || result["_service"].(map[string]any)["sdl"] != doc || result["_entities"].([]any)[0].(map[string]any)["sku"] != "SKU-1" {
				t.Fatal(err, result)
			}
		}
	}
}

func TestSubgraphRejectsInvalidLinks(t *testing.T) {
	for _, link := range []string{
		`@link(url:"https://specs.apollo.dev/link/v1.1")`,
		`@link(url:"https://specs.apollo.dev/link/v1.0") @link(url:"https://specs.apollo.dev/link/v1.0/")`,
		`@link(url:"https://specs.apollo.dev/link/v1.0",import:["@key"])`,
		`@link(url:"https://specs.apollo.dev/link/v1.0",import:[{name:"Purpose",as:"@directive"}])`,
		`@link(url:"https://specs.apollo.dev/link/v1.0",import:["Import","Import"])`,
		`@link(url:"https://specs.apollo.dev/link/v1.0",import:[{name:"Import",name:"Purpose"}])`,
		`@link(url:"https://specs.apollo.dev/link/v1.0",import:[{name:"Import",as:"First",as:"Second"}])`,
		`@link(url:"https://specs.apollo.dev/link/v1.0",import:[{name:"Import",alias:"Element"}])`,
		`@link(url:"https://specs.apollo.dev/link/v1.0",import:[{name:"@link",as:"@other"}])`,
		`@link(url:"https://specs.apollo.dev/link/v1.0",import:[Purpose])`,
		`@link(url:"https://specs.apollo.dev/link/v1.0",import:[{name:"Import",as:"bad name"}])`,
		`@link(url:"https://specs.apollo.dev/link/v1.0",import:["Purpose"]) @link(url:"https://specs.apollo.dev/federation/v2.3", import:[{name:"FieldSet",as:"Purpose"}])`,
		`@link(url:"https://specs.apollo.dev/federation/v2.3",import:["Purpose"])`,
		`@link(url:"https://example.com/link/v1.0")`,
	} {
		if _, err := CompileProjectSchema("extend schema "+link+" type Query{ ok:Boolean }", true); err == nil {
			t.Errorf("accepted %s", link)
		}
	}
}
