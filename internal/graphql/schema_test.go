package graphql

import (
	"strings"
	"testing"
)

func TestCompileSchema(t *testing.T) {
	for _, input := range []string{
		"type Query { book: Book } type Book { id: ID! } extend type Query { books: [Book!]! }",
		"schema { query: Catalog } type Catalog { id: ID! }",
		"interface Item { id: ID! } type Book implements Item { id: ID! } type Query { items: [Item] }",
	} {
		if _, err := CompileSchema(input); err != nil {
			t.Fatalf("%s: %v", input, err)
		}
	}
	for _, input := range []string{"", "query Books { id }", "type Query { book: Missing }", "type Book {id:ID}",
		"scalar Query", "extend type Query { id: ID }", "type Query {id:ID id:Int}", "type Query {id:Int}\x00",
		"type Query {id:Int}" + strings.Repeat(" ", MaxSchemaBytes),
	} {
		if _, err := CompileSchema(input); err == nil {
			t.Errorf("accepted invalid schema of %d bytes", len(input))
		}
	}
}
