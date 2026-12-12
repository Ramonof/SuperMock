package graphql

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// Variables come from JSON, so input coercion must distinguish a JSON string
// from a number and an absent input field from an explicit null.
func coerceVariables(schema *ast.Schema, op *ast.OperationDefinition, raw map[string]any) (map[string]any, error) {
	values := make(map[string]any, len(op.VariableDefinitions))
	for _, v := range op.VariableDefinitions {
		input, ok := raw[v.Variable]
		if !ok && v.DefaultValue != nil {
			value, err := v.DefaultValue.Value(nil)
			if err != nil {
				return nil, err
			}
			values[v.Variable] = value
			continue
		}
		if !ok && !v.Type.NonNull {
			continue
		}
		value, err := coerceInput(schema, v.Type, input, "$"+v.Variable, 0)
		if err != nil {
			return nil, err
		}
		values[v.Variable] = value
	}
	return values, nil
}

func coerceInput(schema *ast.Schema, t *ast.Type, input any, path string, depth int) (any, error) {
	if depth > 128 {
		return nil, errComplex
	}
	if input == nil {
		if t.NonNull {
			return nil, fmt.Errorf("%s requires %s", path, t)
		}
		return nil, nil
	}
	if t.Elem != nil {
		list, ok := input.([]any)
		if !ok {
			list = []any{input}
		}
		for i, item := range list {
			value, err := coerceInput(schema, t.Elem, item, fmt.Sprintf("%s[%d]", path, i), depth+1)
			if err != nil {
				return nil, err
			}
			list[i] = value
		}
		return list, nil
	}
	d := schema.Types[t.NamedType]
	switch d.Kind {
	case ast.InputObject:
		object, ok := input.(map[string]any)
		if !ok {
			break
		}
		for name := range object {
			if d.Fields.ForName(name) == nil {
				return nil, fmt.Errorf("unknown input field in %s", path)
			}
		}
		if d.Directives.ForName("oneOf") != nil {
			if len(object) != 1 {
				return nil, fmt.Errorf("%s requires exactly one input field", path)
			}
			for _, v := range object {
				if v == nil {
					return nil, fmt.Errorf("%s requires a non-null input field", path)
				}
			}
		}
		for _, f := range d.Fields {
			item, exists := object[f.Name]
			if !exists && f.DefaultValue != nil {
				v, err := f.DefaultValue.Value(nil)
				if err != nil {
					return nil, err
				}
				object[f.Name] = v
				continue
			}
			if !exists && !f.Type.NonNull {
				continue
			}
			v, err := coerceInput(schema, f.Type, item, path+"."+f.Name, depth+1)
			if err != nil {
				return nil, err
			}
			object[f.Name] = v
		}
		return object, nil
	case ast.Enum:
		if s, ok := input.(string); ok && d.EnumValues.ForName(s) != nil {
			return s, nil
		}
	case ast.Scalar:
		switch d.Name {
		case "Boolean":
			if v, ok := input.(bool); ok {
				return v, nil
			}
		case "String":
			if v, ok := input.(string); ok {
				return v, nil
			}
		case "ID":
			if v, ok := input.(string); ok {
				return v, nil
			}
			if v, ok := input.(json.Number); ok && !strings.ContainsAny(string(v), ".eE") {
				return string(v), nil
			}
		case "Int", "Float":
			if v, ok := input.(json.Number); ok {
				n, err := v.Float64()
				if err == nil && d.Name == "Float" {
					return n, nil
				}
				if err == nil && n >= math.MinInt32 && n <= math.MaxInt32 && n == math.Trunc(n) {
					// A decimal just above an integer may round to it as float64.
					i, err := strconv.ParseInt(string(v), 10, 32)
					if err == nil {
						return i, nil
					}
					if integralJSONNumber(v) {
						return int64(n), nil
					}
				}
			}
		default:
			return input, nil
		}
	}
	return nil, fmt.Errorf("%s must be a %s", path, t)
}

// Check the decimal point in the original token before accepting a JSON number
// with a fraction or exponent as an Int.
func integralJSONNumber(n json.Number) bool {
	s := strings.TrimPrefix(n.String(), "-")
	mantissa, expText, _ := strings.Cut(strings.ToLower(s), "e")
	integer, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimRight(integer+fraction, "0")
	if digits == "" {
		return true
	}
	exp := 0
	if expText != "" {
		var err error
		exp, err = strconv.Atoi(expText)
		if err != nil {
			return false
		}
	}
	return exp >= len(digits)-len(integer)
}
