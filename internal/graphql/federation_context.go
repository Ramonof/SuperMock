package graphql

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

var contextIdentifier = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9]*$`)
var contextReference = regexp.MustCompile(`^(?:[\s,]|#[^\r\n]*)*\$(?:[\s,]|#[^\r\n]*)*([a-zA-Z][a-zA-Z0-9]*)\b`)

func contextArgument(d *ast.Directive, name string) string {
	if len(d.Arguments) != 1 || d.Arguments[0].Name != name {
		return ""
	}
	v := d.Arguments[0].Value
	if v.Kind != ast.StringValue && v.Kind != ast.BlockValue {
		return ""
	}
	return v.Raw
}

// Context is transported by the router as an ordinary argument in the
// entity fetch. Validate references only after extensions and keys are merged.
func (sg *subgraph) validateContexts(schema *ast.Schema) error {
	if sg.contextName == "" {
		return nil
	}
	sources := map[string][]*ast.Definition{}
	for _, def := range schema.Types {
		for _, d := range def.Directives.ForNames(sg.contextName) {
			name := contextArgument(d, "name")
			if !contextIdentifier.MatchString(name) {
				return fmt.Errorf("invalid @%s name on %s", sg.contextName, def.Name)
			}
			sources[name] = append(sources[name], def)
		}
	}
	for _, directive := range schema.Directives {
		for _, arg := range directive.Arguments {
			if arg.Directives.ForName(sg.fromContextName) != nil {
				return fmt.Errorf("@%s is only valid on field arguments", sg.fromContextName)
			}
		}
	}
	for _, def := range schema.Types {
		for _, field := range def.Fields {
			for _, arg := range field.Arguments {
				d := arg.Directives.ForName(sg.fromContextName)
				if d == nil {
					continue
				}
				if def.Kind != ast.Object || len(sg.keys[def.Name]) == 0 || arg.DefaultValue != nil || arg.Type.NonNull {
					return fmt.Errorf("@%s requires a nullable argument without a default on a resolvable entity: %s.%s(%s)", sg.fromContextName, def.Name, field.Name, arg.Name)
				}
				for _, iface := range def.Interfaces {
					if schema.Types[iface].Fields.ForName(field.Name) != nil {
						return fmt.Errorf("cannot use @%s on interface field %s.%s", sg.fromContextName, iface, field.Name)
					}
				}
				source := contextArgument(d, "field")
				if !validContextReference(schema, sources, source, arg.Type) {
					return fmt.Errorf("invalid @%s selection for %s.%s(%s)", sg.fromContextName, def.Name, field.Name, arg.Name)
				}
			}
		}
	}
	return nil
}

func validContextReference(schema *ast.Schema, sources map[string][]*ast.Definition, source string, want *ast.Type) bool {
	prefix := contextReference.FindStringSubmatch(source)
	if prefix == nil || len(sources[prefix[1]]) == 0 {
		return false
	}
	input := "fragment Value on Context " + strings.TrimPrefix(source, prefix[0])
	doc, err := parser.ParseQueryWithTokenLimit(&ast.Source{Input: input}, 2048)
	if err != nil || len(doc.Fragments) != 1 || len(doc.Operations) != 0 || len(doc.Fragments[0].Directives) > 0 {
		return false
	}
	set := doc.Fragments[0].SelectionSet
	for _, def := range sources[prefix[1]] {
		if !contextSelection(schema, def, set, want, 0) {
			return false
		}
	}
	return true
}

// Each possible runtime type must yield at most one path. Multiple inline
// fragments are allowed when their concrete types are disjoint.
func contextSelection(schema *ast.Schema, def *ast.Definition, set ast.SelectionSet, want *ast.Type, depth int) bool {
	if depth > 64 || len(set) == 0 || def == nil {
		return false
	}
	used := map[string]bool{}
	for _, sel := range set {
		switch s := sel.(type) {
		case *ast.Field:
			if len(set) != 1 || s.Alias != s.Name || len(s.Arguments)+len(s.Directives) > 0 {
				return false
			}
			field := def.Fields.ForName(s.Name)
			if field == nil {
				return false
			}
			for _, arg := range field.Arguments {
				if arg.Type.NonNull && arg.DefaultValue == nil {
					return false
				}
			}
			if len(s.SelectionSet) == 0 {
				return field.Type.IsCompatible(want)
			}
			inner := field.Type
			for inner.Elem != nil {
				if want.Elem == nil {
					return false
				}
				inner, want = inner.Elem, want.Elem
			}
			return contextSelection(schema, schema.Types[inner.Name()], s.SelectionSet, want, depth+1)
		case *ast.InlineFragment:
			target := schema.Types[s.TypeCondition]
			if target == nil || len(s.Directives) > 0 {
				return false
			}
			matched := false
			for _, object := range schema.GetPossibleTypes(def) {
				if object.Kind != ast.Object || !slices.Contains(schema.GetPossibleTypes(target), object) {
					continue
				}
				if used[object.Name] {
					return false
				}
				used[object.Name], matched = true, true
			}
			if !matched || !contextSelection(schema, target, s.SelectionSet, want, depth+1) {
				return false
			}
		default:
			return false
		}
	}
	return true
}
