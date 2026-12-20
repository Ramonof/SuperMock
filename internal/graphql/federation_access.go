package graphql

import (
	"fmt"
	"slices"

	"github.com/vektah/gqlparser/v2/ast"
)

// Validate the metadata we advertise to a composing router. The router,
// which has the caller's identity and policy configuration, enforces it.
func validateAuthorization(sdl *ast.SchemaDocument, names map[string]string, minor int) error {
	for _, def := range slices.Concat(sdl.Definitions, sdl.Extensions) {
		restrict := minor >= 9 && (def.Kind == ast.Interface || def.Directives.ForName(names["interfaceObject"]) != nil)
		check := func(dirs ast.DirectiveList) error {
			for _, name := range []string{"authenticated", "requiresScopes", "policy"} {
				alias := names[name]
				if alias == "" {
					continue
				}
				uses := dirs.ForNames(alias)
				if len(uses) == 0 {
					continue
				}
				if restrict || len(uses) > 1 {
					return fmt.Errorf("invalid @%s on %s", alias, def.Name)
				}
				if name == "authenticated" {
					continue
				}
				key := "scopes"
				if name == "policy" {
					key = "policies"
				}
				args := uses[0].Arguments
				if len(args) != 1 || args[0].Name != key || !authorizationStrings(args[0].Value, 2) {
					return fmt.Errorf("@%s requires %s containing strings", alias, key)
				}
			}
			return nil
		}
		if err := check(def.Directives); err != nil {
			return err
		}
		for _, field := range def.Fields {
			if err := check(field.Directives); err != nil {
				return err
			}
		}
	}
	return nil
}

// GraphQL permits coercing a single item to a one-element list.
func authorizationStrings(v *ast.Value, depth int) bool {
	if v.Kind == ast.StringValue || v.Kind == ast.BlockValue {
		return true
	}
	if depth == 0 || v.Kind != ast.ListValue {
		return false
	}
	for _, child := range v.Children {
		if !authorizationStrings(child.Value, depth-1) {
			return false
		}
	}
	return true
}
