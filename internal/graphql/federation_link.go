package graphql

import (
	"errors"
	"fmt"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// Keep the @ marker until the caller has checked which specification owns
// each import. A type and a directive can have the same GraphQL name.
func linkImports(d *ast.Directive) (map[string]string, error) {
	imports := d.Arguments.ForName("import")
	if imports == nil {
		return nil, nil
	}
	if imports.Value.Kind != ast.ListValue {
		return nil, errors.New("expected a list of @link imports")
	}
	names := make(map[string]string, len(imports.Value.Children))
	for _, item := range imports.Value.Children {
		value := item.Value
		var name, alias string
		switch value.Kind {
		case ast.StringValue, ast.BlockValue:
			name, alias = value.Raw, value.Raw
		case ast.ObjectValue:
			original, as := value.Children.ForName("name"), value.Children.ForName("as")
			if !linkString(original) {
				return nil, errors.New("expected a name in @link import")
			}
			name, alias = original.Raw, original.Raw
			fields := 1
			if as != nil {
				if !linkString(as) {
					return nil, errors.New("expected a string alias in @link import")
				}
				alias = as.Raw
				fields++
			}
			if len(value.Children) != fields {
				return nil, errors.New("unknown or duplicate @link import field")
			}
		default:
			return nil, errors.New("invalid @link import")
		}
		if strings.HasPrefix(name, "@") != strings.HasPrefix(alias, "@") || !graphName.MatchString(strings.TrimPrefix(alias, "@")) || names[name] != "" {
			return nil, fmt.Errorf("invalid or duplicate @link import %q", name)
		}
		names[name] = alias
	}
	return names, nil
}

func linkString(v *ast.Value) bool {
	return v != nil && (v.Kind == ast.StringValue || v.Kind == ast.BlockValue)
}

func linkNamespace(d *ast.Directive, fallback string) (string, error) {
	as := d.Arguments.ForName("as")
	if as == nil {
		return fallback, nil
	}
	if !linkString(as.Value) || !graphName.MatchString(as.Value.Raw) {
		return "", errors.New("invalid @link namespace")
	}
	return as.Value.Raw, nil
}

func linkSpecification(names map[string]string, d *ast.Directive, imports map[string]string) error {
	namespace, err := linkNamespace(d, "link")
	if err != nil {
		return err
	}
	names["Purpose"] = namespace + "__Purpose"
	names["Import"] = namespace + "__Import"
	for name, alias := range imports {
		switch name {
		case "Purpose", "Import":
			names[name] = alias
		case "@link":
			if alias != "@link" {
				return errors.New("renaming @link is not supported")
			}
		default:
			return fmt.Errorf("unknown link specification import %q", name)
		}
	}
	return nil
}
