package graphql

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
	"github.com/vektah/gqlparser/v2/validator"
)

const MaxSchemaBytes = 2 << 20

type Schema struct {
	*ast.Schema
	subgraph      *subgraph
	responseLimit int
}

// ResponseLimit reserves room for one complete SDL discovery result, including
// JSON escaping, even when the uploaded schema exceeds the normal mock limit.
func (s *Schema) ResponseLimit() int { return s.responseLimit }

func CompileSchema(document string) (*Schema, error) { return CompileProjectSchema(document, false) }

func CompileProjectSchema(document string, federated bool) (*Schema, error) {
	if len(document) > MaxSchemaBytes || !utf8.ValidString(document) || strings.ContainsRune(document, 0) {
		return nil, errors.New("schema must be UTF-8 text of at most 2 MiB")
	}
	sdl, err := parser.ParseSchemasWithLimit(100000, validator.Prelude, &ast.Source{Name: "schema.graphql", Input: document})
	if err != nil {
		return nil, err
	}
	var federation *subgraph
	if federated {
		federation, err = prepareSubgraph(sdl, document)
		if err != nil {
			return nil, err
		}
	}
	if len(sdl.Extensions) > 0 {
		defined := make(map[string]bool, len(sdl.Definitions))
		for _, def := range sdl.Definitions {
			defined[def.Name] = true
		}
		for _, ext := range sdl.Extensions {
			if !defined[ext.Name] {
				return nil, fmt.Errorf("cannot extend undefined type %s", ext.Name)
			}
		}
	}
	schema, err := validator.ValidateSchemaDocument(sdl)
	if err != nil {
		return nil, err
	}
	if schema.Query == nil {
		return nil, errors.New("schema requires a query root object")
	}
	for _, root := range []*ast.Definition{schema.Query, schema.Mutation, schema.Subscription} {
		if root != nil && root.Kind != ast.Object {
			return nil, fmt.Errorf("operation root %s must be an object type", root.Name)
		}
	}
	if federation != nil {
		if err := federation.validateKeys(schema); err != nil {
			return nil, err
		}
		if err := federation.validateContexts(schema); err != nil {
			return nil, err
		}
	}
	limit := 1 << 20
	if federated {
		encoded, _ := json.Marshal(document)
		limit = max(limit, len(encoded)+1024)
	}
	return &Schema{schema, federation, limit}, nil
}
