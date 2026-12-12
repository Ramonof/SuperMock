package graphql

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"unicode/utf8"

	"github.com/vektah/gqlparser/v2/ast"
)

// ResponseIssue describes a schema rule without including the response value.
type ResponseIssue struct{ Path, Rule string }

func (e *ResponseIssue) Error() string { return e.Path + ": " + e.Rule }
func issue(path, rule string) error    { return &ResponseIssue{Path: path, Rule: rule} }

// A nil operation still permits validation of the response envelope after an
// invalid request in warning mode.
func (op *PreparedOperation) ValidateResponse(ctx context.Context, body []byte) error {
	limit := 1 << 20
	if op != nil {
		limit = op.schema.ResponseLimit()
	}
	if len(body) > limit {
		return issue("$", fmt.Sprintf("response exceeds %d bytes", limit))
	}
	if !utf8.Valid(body) || !json.Valid(body) {
		return issue("$", "expected a JSON response")
	}
	var response map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if decoder.Decode(&response) != nil || response == nil {
		return issue("$", "expected a response object")
	}
	for key := range response {
		if key != "data" && key != "errors" && key != "extensions" {
			return issue("$", "unexpected response entry")
		}
	}
	if extensions, ok := response["extensions"]; ok {
		if _, ok := extensions.(map[string]any); !ok {
			return issue("$.extensions", "expected an object")
		}
	}
	errs, hasErrors := response["errors"]
	if hasErrors {
		items, ok := errs.([]any)
		if !ok || len(items) == 0 {
			return issue("$.errors", "expected a nonempty list")
		}
		for i, item := range items {
			path := fmt.Sprintf("$.errors[%d]", i)
			e, ok := item.(map[string]any)
			if !ok {
				return issue(path, "expected an error object")
			}
			if _, ok := e["message"].(string); !ok {
				return issue(path+".message", "expected a message string")
			}
			if ext, ok := e["extensions"]; ok {
				if _, ok := ext.(map[string]any); !ok {
					return issue(path+".extensions", "expected an object")
				}
			}
			if p, exists := e["path"]; exists {
				parts, ok := p.([]any)
				if !ok || len(parts) == 0 {
					return issue(path+".path", "expected a nonempty list")
				}
				for _, part := range parts {
					if _, ok := part.(string); !ok && !indexValue(part, 0) {
						return issue(path+".path", "expected a field name or list index")
					}
				}
			}
			if loc, exists := e["locations"]; exists {
				list, ok := loc.([]any)
				if !ok {
					return issue(path+".locations", "expected a list")
				}
				for _, x := range list {
					m, ok := x.(map[string]any)
					if !ok || !indexValue(m["line"], 1) || !indexValue(m["column"], 1) {
						return issue(path+".locations", "expected positive line and column numbers")
					}
				}
			}
		}
	}
	data, ok := response["data"]
	if !ok || data == nil {
		if hasErrors {
			return nil
		}
		return issue("$.data", "a result without data requires errors")
	}
	object, ok := data.(map[string]any)
	if !ok {
		return issue("$.data", "expected an object")
	}
	if op == nil {
		return nil
	}
	g := generator{ctx: ctx, schema: op.schema.Schema, vars: op.vars, remaining: 80000}
	return g.checkObject(op.root, op.set, object, "$.data")
}

func indexValue(v any, min int64) bool {
	n, ok := v.(json.Number)
	if !ok {
		return false
	}
	i, err := n.Int64()
	return err == nil && i >= min
}

func (g *generator) checkObject(def *ast.Definition, set ast.SelectionSet, obj map[string]any, path string) error {
	fields, err := g.selectedFields(def, set)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, alias := range names {
		sel := fields[alias]
		value, ok := obj[alias]
		fieldPath := path + "." + alias
		if !ok {
			return issue(fieldPath, "selected field is missing")
		}
		if sel.field.Name == "__typename" {
			if name, ok := value.(string); !ok || name != def.Name {
				return issue(fieldPath, "unexpected concrete type")
			}
			continue
		}
		decl := def.Fields.ForName(sel.field.Name)
		if decl == nil {
			decl = sel.field.Definition
		}
		if err := g.checkValue(decl.Type, sel.children, value, fieldPath); err != nil {
			return err
		}
	}
	if len(obj) != len(fields) {
		return issue(path, "response contains fields outside the selection")
	}
	return nil
}

func (g *generator) checkValue(t *ast.Type, set ast.SelectionSet, v any, path string) error {
	if err := g.spend(0); err != nil {
		return err
	}
	if v == nil {
		if t.NonNull {
			return issue(path, "non-null field contains null")
		}
		return nil
	}
	if t.Elem != nil {
		list, ok := v.([]any)
		if !ok {
			return issue(path, "expected a list")
		}
		for i, item := range list {
			if err := g.checkValue(t.Elem, set, item, path+"["+strconv.Itoa(i)+"]"); err != nil {
				return err
			}
		}
		return nil
	}
	d := g.schema.Types[t.NamedType]
	switch d.Kind {
	case ast.Object, ast.Interface, ast.Union:
		obj, ok := v.(map[string]any)
		if !ok {
			return issue(path, "expected an object")
		}
		if d.Kind == ast.Object {
			return g.checkObject(d, set, obj, path)
		}
		// The response may omit __typename or give it an alias. Accept any
		// possible concrete type satisfying the complete selection.
		for _, possible := range g.schema.GetPossibleTypes(d) {
			if possible.Kind != ast.Object {
				continue
			}
			err := g.checkObject(possible, set, obj, path)
			if err == nil {
				return nil
			}
			var mismatch *ResponseIssue
			if !errors.As(err, &mismatch) {
				return err
			}
		}
		return issue(path, "response matches no concrete type of "+d.Name)
	case ast.Enum:
		if s, ok := v.(string); ok && d.EnumValues.ForName(s) != nil {
			return nil
		}
	case ast.Scalar:
		switch d.Name {
		case "String", "ID":
			if _, ok := v.(string); ok {
				return nil
			}
		case "Boolean":
			if _, ok := v.(bool); ok {
				return nil
			}
		case "Int", "Float":
			if n, ok := v.(json.Number); ok {
				f, err := n.Float64()
				if err == nil && (d.Name == "Float" || f >= math.MinInt32 && f <= math.MaxInt32 && integralJSONNumber(n)) {
					return nil
				}
			}
		default:
			return nil // The SDL does not specify a custom scalar's serialization.
		}
	}
	return issue(path, "expected "+d.Name)
}
