package graphql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
	"github.com/vektah/gqlparser/v2/validator"
	"github.com/vektah/gqlparser/v2/validator/rules"
)

var queryRules = rules.NewDefaultRules()
var errComplex = errors.New("GraphQL operation exceeds the mock response complexity limit")
var ErrGetMutation = errors.New("use POST for a GraphQL mutation")
var standardGeneration, _ = CompileGeneration([]byte("{}"))

// HasOperation distinguishes GraphQL documents from ordinary REST searches
// before routing a fallback. Operation choice and variable types are validated
// separately so a malformed envelope can still receive a GraphQL error.
func HasOperation(r *http.Request, body []byte) bool {
	var envelope struct{ Query string }
	if r.Method == http.MethodGet {
		envelope.Query = r.URL.Query().Get("query")
	} else if json.Unmarshal(body, &envelope) != nil {
		return false
	}
	if len(envelope.Query) == 0 || len(envelope.Query) > 64<<10 {
		return false
	}
	doc, err := parser.ParseQueryWithTokenLimit(&ast.Source{Input: envelope.Query}, 8192)
	return err == nil && len(doc.Operations) > 0
}

func Generate(schema *Schema, r *http.Request, body []byte, settings *Generation) (map[string]any, error) {
	op, err := Prepare(schema, r, body)
	if err != nil {
		return nil, err
	}
	if settings == nil {
		settings = standardGeneration
	}
	g := generator{ctx: r.Context(), schema: schema.Schema, subgraph: schema.subgraph, vars: op.vars, remaining: 24000, bytesLeft: schema.ResponseLimit(), settings: settings}
	return g.object(op.root, op.set, nil)
}

type PreparedOperation struct {
	schema *Schema
	root   *ast.Definition
	set    ast.SelectionSet
	vars   map[string]any
}

func Prepare(schema *Schema, r *http.Request, body []byte) (*PreparedOperation, error) {
	query, name, vars, err := readOperation(r, body)
	if err != nil {
		return nil, err
	}
	if len(query) == 0 || len(query) > 64<<10 {
		return nil, errors.New("GraphQL query must contain 1 to 65536 bytes")
	}
	doc, err := parser.ParseQueryWithTokenLimit(&ast.Source{Name: "query", Input: query}, 8192)
	if err != nil {
		return nil, err
	}
	if _, err := boundSelections(doc, nil); err != nil {
		return nil, err
	}
	if problems := validator.ValidateWithRules(schema.Schema, doc, queryRules); len(problems) > 0 {
		return nil, problems[0]
	}
	op := doc.Operations.ForName(name)
	if op == nil {
		return nil, errors.New("specify an operationName that selects one operation")
	}
	root := schema.Query
	switch op.Operation {
	case ast.Mutation:
		if r.Method == http.MethodGet {
			return nil, ErrGetMutation
		}
		root = schema.Mutation
	case ast.Subscription:
		return nil, errors.New("streaming subscriptions are unavailable over this endpoint")
	}
	if root == nil {
		return nil, errors.New("operation has no schema root")
	}
	vars, err = coerceVariables(schema.Schema, op, vars)
	if err != nil {
		return nil, err
	}
	return &PreparedOperation{schema, root, op.SelectionSet, vars}, nil
}

// Bound fragment expansion before validation, including unused operations.
// When recording an operation, also collect its transitively used fragments.
func boundSelections(doc *ast.QueryDocument, selected *ast.OperationDefinition) (map[string]bool, error) {
	var used map[string]bool
	if selected != nil {
		used = make(map[string]bool)
	}
	fragments := map[string]ast.SelectionSet{}
	for _, f := range doc.Fragments {
		fragments[f.Name] = f.SelectionSet
	}
	left := 16000
	var walk func(ast.SelectionSet, int, bool) error
	walk = func(set ast.SelectionSet, depth int, collect bool) error {
		if depth > 128 {
			return errComplex
		}
		for _, s := range set {
			left--
			if left < 0 {
				return errComplex
			}
			var child ast.SelectionSet
			switch n := s.(type) {
			case *ast.Field:
				child = n.SelectionSet
			case *ast.InlineFragment:
				child = n.SelectionSet
			case *ast.FragmentSpread:
				if collect {
					used[n.Name] = true
				}
				child = fragments[n.Name]
			}
			if len(child) != 0 {
				if err := walk(child, depth+1, collect); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, op := range doc.Operations {
		if err := walk(op.SelectionSet, 0, op == selected); err != nil {
			return nil, err
		}
	}
	for _, f := range doc.Fragments {
		if err := walk(f.SelectionSet, 0, false); err != nil {
			return nil, err
		}
	}
	return used, nil
}

type generator struct {
	subgraph             *subgraph
	settings             *Generation
	ctx                  context.Context
	schema               *ast.Schema
	vars                 map[string]any
	remaining, bytesLeft int
}

func (g *generator) spend(bytes int) error {
	g.remaining--
	g.bytesLeft -= bytes
	if g.remaining < 0 || g.bytesLeft < 0 {
		return errComplex
	}
	return g.ctx.Err()
}

func (g *generator) included(d ast.DirectiveList) bool {
	for _, dir := range d {
		if dir.Name != "skip" && dir.Name != "include" {
			continue
		}
		arg := dir.Arguments.ForName("if")
		v, _ := arg.Value.Value(g.vars)
		if (dir.Name == "skip" && v == true) || (dir.Name == "include" && v == false) {
			return false
		}
	}
	return true
}

func (g *generator) applies(name string, object *ast.Definition) bool {
	if name == "" || name == object.Name {
		return true
	}
	for _, d := range g.schema.PossibleTypes[name] {
		if d == object {
			return true
		}
	}
	return false
}

type selectedField struct {
	field    *ast.Field
	children ast.SelectionSet
}

func (g *generator) selectedFields(def *ast.Definition, set ast.SelectionSet) (map[string]*selectedField, error) {
	fields := map[string]*selectedField{}
	visited := map[string]bool{}
	var collect func(ast.SelectionSet) error
	collect = func(set ast.SelectionSet) error {
		for _, entry := range set {
			if err := g.spend(0); err != nil {
				return err
			}
			switch n := entry.(type) {
			case *ast.Field:
				if !g.included(n.Directives) {
					continue
				}
				f := fields[n.Alias]
				if f == nil {
					f = &selectedField{field: n}
					fields[n.Alias] = f
				}
				f.children = append(f.children, n.SelectionSet...)
			case *ast.InlineFragment:
				if g.included(n.Directives) && g.applies(n.TypeCondition, def) {
					if err := collect(n.SelectionSet); err != nil {
						return err
					}
				}
			case *ast.FragmentSpread:
				if !visited[n.Name] && g.included(n.Directives) && g.applies(n.Definition.TypeCondition, def) {
					visited[n.Name] = true
					if err := collect(n.Definition.SelectionSet); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	if err := collect(set); err != nil {
		return nil, err
	}
	return fields, nil
}

func (g *generator) object(def *ast.Definition, set ast.SelectionSet, meta any) (map[string]any, error) {
	fields, err := g.selectedFields(def, set)
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(fields))
	for alias, sel := range fields {
		if err := g.spend(len(alias) + 4); err != nil {
			return nil, err
		}
		f := sel.field
		if f.Name == "__typename" {
			if err := g.spend(len(def.Name)); err != nil {
				return nil, err
			}
			out[alias] = def.Name
			continue
		}
		if g.subgraph != nil {
			value, handled, err := g.subgraphField(def, meta, sel)
			if err != nil {
				return nil, err
			}
			if handled {
				out[alias] = value
				continue
			}
		}
		_, entity := meta.(representation)
		if (meta != nil && !entity) || f.Name == "__type" || f.Name == "__schema" {
			value, err := g.introspect(meta, f, sel.children)
			if err != nil {
				return nil, err
			}
			out[alias] = value
			continue
		}
		// A concrete object may narrow the return type declared by its interface.
		decl := def.Fields.ForName(f.Name)
		value, err := g.value(decl.Type, sel.children)
		if err != nil {
			return nil, err
		}
		out[alias] = value
	}
	return out, nil
}

func (g *generator) value(typ *ast.Type, set ast.SelectionSet) (any, error) {
	if err := g.spend(24); err != nil {
		return nil, err
	}
	if typ.Elem != nil {
		items := make([]any, g.settings.listSize)
		for i := range items {
			v, err := g.value(typ.Elem, set)
			if err != nil {
				return nil, err
			}
			items[i] = v
		}
		return items, nil
	}
	d := g.schema.Types[typ.NamedType]
	if d.IsAbstractType() {
		var objects []*ast.Definition
		for _, possible := range g.schema.GetPossibleTypes(d) {
			if possible.Kind == ast.Object {
				objects = append(objects, possible)
			}
		}
		if len(objects) == 0 {
			return nil, fmt.Errorf("no concrete object for %s", d.Name)
		}
		d = objects[rand.IntN(len(objects))]
	}
	switch d.Kind {
	case ast.Object:
		return g.object(d, set, nil)
	case ast.Enum:
		name := d.EnumValues[rand.IntN(len(d.EnumValues))].Name
		return name, g.spend(len(name))
	default:
		switch d.Name {
		case "Int":
			return g.settings.modelInt(), nil
		case "Float":
			v := g.settings.modelFloat()
			return v, g.spend(len(v))
		case "Boolean":
			if g.settings.boolean != nil {
				return *g.settings.boolean, nil
			}
			return rand.IntN(2) == 1, nil
		case "ID":
			v := g.settings.id()
			return v, g.spend(len(v))
		case "String":
			v := g.settings.text()
			return v, g.spend(len(v))
		default:
			return fmt.Sprintf("mock-%x", rand.Uint64()), nil
		}
	}
}
