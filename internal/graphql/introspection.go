package graphql

import (
	"maps"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

func namedType(def *ast.Definition) any {
	if def == nil {
		return nil
	}
	return &ast.Type{NamedType: def.Name}
}

func (g *generator) introspect(parent any, f *ast.Field, children ast.SelectionSet) (any, error) {
	v := g.metaValue(parent, f)
	return g.projectMeta(v, children)
}

func (g *generator) projectMeta(value any, set ast.SelectionSet) (any, error) {
	if err := g.spend(8); err != nil {
		return nil, err
	}
	var name string
	switch v := value.(type) {
	case *ast.Schema:
		name = "__Schema"
	case *ast.Type:
		name = "__Type"
	case *ast.DirectiveDefinition:
		name = "__Directive"
	case *ast.FieldDefinition:
		name = "__Field"
	case *ast.EnumValueDefinition:
		name = "__EnumValue"
	case *ast.ArgumentDefinition:
		name = "__InputValue"
	case []any:
		for i, item := range v {
			result, err := g.projectMeta(item, set)
			if err != nil {
				return nil, err
			}
			v[i] = result
		}
		return v, nil
	case string:
		return v, g.spend(len(v))
	default:
		return v, nil
	}
	return g.object(g.schema.Types[name], set, value)
}

func metaArguments(args ast.ArgumentDefinitionList, include bool) []any {
	out := []any{}
	for _, arg := range args {
		if include || arg.Directives.ForName("deprecated") == nil {
			out = append(out, arg)
		}
	}
	return out
}

func metadata(name, description string, dirs ast.DirectiveList, field string) any {
	switch field {
	case "name":
		return name
	case "description":
		if description != "" {
			return description
		}
	case "isDeprecated":
		return dirs.ForName("deprecated") != nil
	case "deprecationReason":
		if d := dirs.ForName("deprecated"); d != nil {
			if a := d.Arguments.ForName("reason"); a != nil {
				v, _ := a.Value.Value(nil)
				return v
			}
			return "No longer supported"
		}
	}
	return nil
}

func (g *generator) metaValue(parent any, f *ast.Field) any {
	include := false
	if a := f.Arguments.ForName("includeDeprecated"); a != nil {
		v, _ := a.Value.Value(g.vars)
		include = v == true
	}
	switch p := parent.(type) {
	case nil:
		if f.Name == "__schema" {
			return g.schema
		}
		name, _ := f.ArgumentMap(g.vars)["name"].(string)
		return namedType(g.schema.Types[name])
	case *ast.Schema:
		switch f.Name {
		case "types":
			all := make([]any, 0, len(p.Types))
			for _, key := range slices.Sorted(maps.Keys(p.Types)) {
				all = append(all, namedType(p.Types[key]))
			}
			return all
		case "directives":
			all := make([]any, 0, len(p.Directives))
			for _, key := range slices.Sorted(maps.Keys(p.Directives)) {
				all = append(all, p.Directives[key])
			}
			return all
		case "queryType":
			return namedType(p.Query)
		case "mutationType":
			return namedType(p.Mutation)
		case "subscriptionType":
			return namedType(p.Subscription)
		case "description":
			return metadata("", p.Description, nil, "description")
		}
	case *ast.Type:
		return g.typeMetadata(p, f.Name, include)
	case *ast.FieldDefinition:
		switch f.Name {
		case "type":
			return p.Type
		case "args":
			return metaArguments(p.Arguments, include)
		}
		return metadata(p.Name, p.Description, p.Directives, f.Name)
	case *ast.ArgumentDefinition:
		switch f.Name {
		case "type":
			return p.Type
		case "defaultValue":
			if p.DefaultValue != nil {
				return p.DefaultValue.String()
			}
			return nil
		}
		return metadata(p.Name, p.Description, p.Directives, f.Name)
	case *ast.EnumValueDefinition:
		return metadata(p.Name, p.Description, p.Directives, f.Name)
	case *ast.DirectiveDefinition:
		switch f.Name {
		case "isRepeatable":
			return p.IsRepeatable
		case "locations":
			return p.Locations
		case "args":
			return metaArguments(p.Arguments, include)
		}
		return metadata(p.Name, p.Description, nil, f.Name)
	}
	return nil
}

func (g *generator) typeMetadata(t *ast.Type, field string, include bool) any {
	if t.NonNull || t.Elem != nil {
		switch field {
		case "kind":
			if t.NonNull {
				return "NON_NULL"
			}
			return "LIST"
		case "ofType":
			if t.NonNull {
				inner := *t
				inner.NonNull = false
				return &inner
			}
			return t.Elem
		}
		return nil
	}
	d := g.schema.Types[t.NamedType]
	switch field {
	case "name", "description":
		return metadata(d.Name, d.Description, d.Directives, field)
	case "kind":
		return string(d.Kind)
	case "isOneOf":
		if d.Kind == ast.InputObject {
			return d.Directives.ForName("oneOf") != nil
		}
	case "specifiedByURL":
		if dir := d.Directives.ForName("specifiedBy"); dir != nil {
			return dir.ArgumentMap(nil)["url"]
		}
	case "fields", "inputFields":
		input := field == "inputFields"
		if (input && d.Kind != ast.InputObject) || (!input && d.Kind != ast.Object && d.Kind != ast.Interface) {
			return nil
		}
		fields := []any{}
		for _, f := range d.Fields {
			if strings.HasPrefix(f.Name, "__") || (!include && f.Directives.ForName("deprecated") != nil) {
				continue
			}
			if input {
				fields = append(fields, &ast.ArgumentDefinition{Name: f.Name, Description: f.Description, Type: f.Type, DefaultValue: f.DefaultValue, Directives: f.Directives})
			} else {
				fields = append(fields, f)
			}
		}
		return fields
	case "interfaces":
		if d.Kind != ast.Object && d.Kind != ast.Interface {
			return nil
		}
		all := []any{}
		for _, n := range d.Interfaces {
			all = append(all, namedType(g.schema.Types[n]))
		}
		return all
	case "possibleTypes":
		if !d.IsAbstractType() {
			return nil
		}
		all := []any{}
		for _, n := range g.schema.GetPossibleTypes(d) {
			if n.Kind == ast.Object {
				all = append(all, namedType(n))
			}
		}
		return all
	case "enumValues":
		if d.Kind != ast.Enum {
			return nil
		}
		values := []any{}
		for _, e := range d.EnumValues {
			if include || e.Directives.ForName("deprecated") == nil {
				values = append(values, e)
			}
		}
		return values
	}
	return nil
}
