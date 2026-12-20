package graphql

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

const cartSubgraph = `extend schema @link(url:"https://specs.apollo.dev/federation/v2.8", as:"fed", import:["@key",{name:"@context",as:"@capture"}])
type Query { cart: Cart }
type Cart @capture(name:"shop") @capture(name:"other") { currency:String! total:Price! }
type Price @key(fields:"id") { id:ID! amount(unit:String @fed__fromContext(field:"$shop { currency }")):Int! }`

func TestSubgraphContext(t *testing.T) {
	for _, source := range []string{cartSubgraph, strings.ReplaceAll(strings.Replace(cartSubgraph, `"@key",`, `"@key","@fromContext",`, 1), "@fed__fromContext", "@fromContext")} {
		schema, err := CompileProjectSchema(source, true)
		if err != nil {
			t.Fatal(err)
		}
		if schema.Types["fed__ContextFieldValue"] == nil {
			t.Fatal("missing context field scalar")
		}
		r := httptest.NewRequest("POST", "/", nil)
		settings, _ := CompileGeneration([]byte(`{"int":{"min":20,"max":20}}`))
		got, err := Generate(schema, r, []byte(`{"query":"query Price($unit:String){ _service{sdl} _entities(representations:[{__typename:\"Price\",id:\"A\"}]){... on Price{id amount(unit:$unit)}} }","variables":{"unit":"GBP"}}`), settings)
		if err != nil || got["_service"].(map[string]any)["sdl"] != source || !reflect.DeepEqual(got["_entities"], []any{map[string]any{"id": "A", "amount": int32(20)}}) {
			t.Fatalf("%#v: %v", got, err)
		}
	}
	for _, tc := range [][2]string{
		{"v2.8", "v2.7"}, {`name:"shop"`, `name:"shop_a"`}, {`name:"shop"`, `name:123`},
		{"$shop", "$missing"}, {"$shop", "shop"}, {"currency }", "missing }"}, {"currency:String!", "currency(filter:Int!):String!"}, {"currency }", "alias:currency }"}, {"currency }", "currency total }"},
		{"currency }", "currency @skip(if:true) }"}, {"currency }", "...X } fragment X on Cart { currency }"},
		{"unit:String", "unit:Int"}, {"unit:String", "unit:String!"}, {"unit:String", "unit:String = \"USD\""},
		{`@key(fields:"id")`, `@key(fields:"id",resolvable:false)`},
		{"$shop { currency }", "$shop { ... on Cart { currency } ... on Cart { currency } }"},
	} {
		doc := strings.Replace(cartSubgraph, tc[0], tc[1], 1)
		if _, err := CompileProjectSchema(doc, true); err == nil {
			t.Errorf("accepted %s", doc)
		}
	}
}

func TestSubgraphContextTypeConditions(t *testing.T) {
	const source = `extend schema @link(url:"https://specs.apollo.dev/federation/v2.8", import:["@context","@fromContext","@key"])
 type Query{cart:Cart}
 union Cart @context(name:"shopping") = Local | Online
 type Local { currency:String! total:Price }
 type Online { info:Details total:Price }
 type Details { code:String }
 type Price @key(fields:"id"){ id:ID! amount(currency:String @fromContext(field:"$shopping { ... on Local { currency } ... on Online { info { code } } }")):Int }`
	if _, err := CompileProjectSchema(source, true); err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{strings.Replace(source, "code:String", "code:Float", 1), strings.Replace(source, "on Local", "on Details", 1), strings.Replace(source, "info { code }", "info", 1)} {
		if _, err := CompileProjectSchema(wrong, true); err == nil {
			t.Errorf("accepted %s", wrong)
		}
	}
}
