package graphql

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestValidateGraphQLResponse(t *testing.T) {
	schema, err := CompileSchema(catalogSDL)
	if err != nil {
		t.Fatal(err)
	}
	query := `query($hide:Boolean!) { book:item { kind:__typename id ... on Book { title @skip(if:$hide) status pages } } hits:results { ... on Book {title} } }`
	body, _ := json.Marshal(map[string]any{"query": query, "variables": map[string]bool{"hide": true}})
	op, err := Prepare(schema, httptest.NewRequest("POST", "/graphql", nil), body)
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{
		`{"data":{"book":{"kind":"Book","id":"one","status":"NEW","pages":23},"hits":[{"title":"A"}]}}`,
		`{"data":{"book":null,"hits":[]},"extensions":{}}`,
		`{"data":null,"errors":[{"message":"failed","locations":[{"line":1,"column":2}],"path":["hits",0,"title"]}]}`,
		`{"errors":[{"message":"failed"}]}`,
	} {
		if err := op.ValidateResponse(context.Background(), []byte(data)); err != nil {
			t.Errorf("%s: %v", data, err)
		}
	}
	for _, data := range []string{
		`{}`, `{"data":null}`, `{"data":{},"errors":[]}`, `{"data":[]}`, `{}{}`, `{"extensions":5}`,
		`{"data":{"book":null,"hits":[null]}}`, `{"data":{"hits":[]}}`, `{"data":{"book":null,"hits":[],"any":1}}`,
		`{"data":{"book":{"kind":"Other","id":"OK","status":"NEW","pages":1},"hits":[]}}`,
		`{"data":{"book":{"kind":"Book","id":3,"status":"NEW","pages":1},"hits":[]}}`,
		`{"data":{"book":{"kind":"Book","id":"id","status":"bad","pages":1},"hits":[]}}`,
		`{"data":{"book":{"kind":"Book","id":"id","status":"NEW","pages":2147483648},"hits":[]}}`,
		`{"errors":[{"foo":"bad"}]}`, `{"errors":[{"message":"e","path":[-1]}]}`,
	} {
		if err := op.ValidateResponse(context.Background(), []byte(data)); err == nil {
			t.Errorf("accepted %s", data)
		}
	}
}

func TestValidateIntrospectionResponse(t *testing.T) {
	schema, err := CompileSchema(catalogSDL)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/graphql", nil)
	body := []byte(`{"query":"{ __schema { queryType { name } } __type(name:\"Book\"){fields {name type{kind}}} }"}`)
	op, err := Prepare(schema, r, body)
	if err != nil {
		t.Fatal(err)
	}
	data, err := Generate(schema, r, body, nil)
	if err != nil {
		t.Fatal(err)
	}
	wire, _ := json.Marshal(map[string]any{"data": data})
	if err := op.ValidateResponse(context.Background(), wire); err != nil {
		t.Fatal(err)
	}
}
