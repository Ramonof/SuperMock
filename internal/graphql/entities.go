package graphql

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

type representation map[string]any

func (g *generator) subgraphField(def *ast.Definition, parent any, sel *selectedField) (any, bool, error) {
	f := sel.field
	if obj, ok := parent.(representation); ok {
		if data, present := obj[f.Name]; present {
			v, err := g.representedValue(def.Fields.ForName(f.Name).Type, sel.children, data)
			return v, true, err
		}
	}
	if def != g.schema.Query || parent != nil {
		return nil, false, nil
	}
	switch f.Name {
	case "_service":
		value, err := g.object(g.schema.Types["_Service"], sel.children, representation{"sdl": g.subgraph.document})
		return value, true, err
	case "_entities":
		input, err := f.Arguments.ForName("representations").Value.Value(g.vars)
		if err != nil {
			return nil, true, err
		}
		list, ok := input.([]any)
		if !ok {
			list = []any{input}
		}
		if len(list) > g.remaining {
			return nil, true, errComplex
		}
		result := make([]any, len(list))
		for i, raw := range list {
			if err := g.spend(4); err != nil {
				return nil, true, err
			}
			obj, _ := raw.(map[string]any)
			name, _ := obj["__typename"].(string)
			for _, key := range g.subgraph.keys[name] {
				valid, err := g.containsKey(g.schema.Types[name], obj, key.fields)
				if err != nil {
					return nil, true, err
				}
				if !valid {
					continue
				}
				result[i], err = g.object(g.schema.Types[name], sel.children, representation(obj))
				if err != nil {
					return nil, true, err
				}
				break
			}
		}
		return result, true, nil
	}
	return nil, false, nil
}

func (g *generator) containsKey(def *ast.Definition, obj map[string]any, set ast.SelectionSet) (bool, error) {
	for _, selection := range set {
		if err := g.spend(0); err != nil {
			return false, err
		}
		f := selection.(*ast.Field) // The field set was checked when loading the schema.
		v := obj[f.Name]
		if v == nil {
			return false, nil
		}
		fieldType := def.Fields.ForName(f.Name).Type
		if len(f.SelectionSet) != 0 {
			child, _ := v.(map[string]any)
			if ok, err := g.containsKey(g.schema.Types[fieldType.Name()], child, f.SelectionSet); !ok || err != nil {
				return ok, err
			}
		} else if err := g.checkValue(fieldType, nil, representedScalar(fieldType.Name(), v), f.Name); err != nil {
			var mismatch *ResponseIssue
			if errors.As(err, &mismatch) {
				return false, nil
			}
			return false, err
		}
	}
	return true, nil
}

func (g *generator) representedValue(t *ast.Type, set ast.SelectionSet, v any) (any, error) {
	if err := g.spend(8); err != nil {
		return nil, err
	}
	if v == nil {
		if t.NonNull {
			return nil, fmt.Errorf("entity field %s requires a value", t)
		}
		return nil, nil
	}
	if t.Elem != nil {
		list, ok := v.([]any)
		if !ok {
			return nil, errors.New("expected an entity field list")
		}
		if len(list) > g.remaining {
			return nil, errComplex
		}
		result := make([]any, len(list))
		for i, item := range list {
			x, err := g.representedValue(t.Elem, set, item)
			if err != nil {
				return nil, err
			}
			result[i] = x
		}
		return result, nil
	}
	def := g.schema.Types[t.NamedType]
	if !def.IsLeafType() {
		obj, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("expected an object for %s", def.Name)
		}
		if def.IsAbstractType() {
			name, _ := obj["__typename"].(string)
			concrete := g.schema.Types[name]
			if concrete == nil || concrete.Kind != ast.Object || !g.applies(def.Name, concrete) {
				return nil, errors.New("invalid concrete entity field type")
			}
			def = concrete
		}
		return g.object(def, set, representation(obj))
	}
	v = representedScalar(def.Name, v)
	if err := g.checkValue(t, set, v, def.Name); err != nil {
		return nil, err
	}
	switch value := v.(type) {
	case string:
		return value, g.spend(len(value))
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		return value, g.spend(len(encoded))
	}
}

// GraphQL literals use native numbers, while JSON variables use json.Number.
func representedScalar(name string, v any) any {
	switch n := v.(type) {
	case float64:
		v = json.Number(strconv.FormatFloat(n, 'g', -1, 64))
	case int64:
		v = json.Number(strconv.FormatInt(n, 10))
	}
	if n, ok := v.(json.Number); ok && name == "ID" && !strings.ContainsAny(n.String(), ".eE") {
		return n.String()
	}
	return v
}
