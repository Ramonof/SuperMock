package graphql

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

type subgraph struct {
	document                     string
	keys                         map[string][]entityKey
	contextName, fromContextName string
}

type entityKey struct {
	fields     ast.SelectionSet
	resolvable bool
}

var graphName = regexp.MustCompile(`^[_A-Za-z][_0-9A-Za-z]*$`)
var federationURL = regexp.MustCompile(`^https://specs\.apollo\.dev/federation/v2\.([0-9]+)/?$`)

// Each signature is installed under the name imported by @link, or the
// specification namespace when the directive is not imported.
var federationDirectives = map[string]string{
	"context":          "(name: String!) repeatable on OBJECT | INTERFACE | UNION",
	"fromContext":      "(field: %s) on ARGUMENT_DEFINITION",
	"authenticated":    "on FIELD_DEFINITION | OBJECT | INTERFACE | SCALAR | ENUM",
	"requiresScopes":   "(scopes: [[%s!]!]!) on FIELD_DEFINITION | OBJECT | INTERFACE | SCALAR | ENUM",
	"policy":           "(policies: [[%s!]!]!) on FIELD_DEFINITION | OBJECT | INTERFACE | SCALAR | ENUM",
	"cost":             "(weight: Int!) on ARGUMENT_DEFINITION | ENUM | FIELD_DEFINITION | INPUT_FIELD_DEFINITION | OBJECT | SCALAR",
	"listSize":         "(assumedSize: Int, slicingArguments: [String!], sizedFields: [String!], requireOneSlicingArgument: Boolean = true) on FIELD_DEFINITION",
	"key":              "(fields: %s!, resolvable: Boolean = true) repeatable on OBJECT | INTERFACE",
	"external":         "(reason: String) on OBJECT | FIELD_DEFINITION",
	"requires":         "(fields: %s!) on FIELD_DEFINITION",
	"provides":         "(fields: %s!) on FIELD_DEFINITION",
	"extends":          "on OBJECT | INTERFACE",
	"shareable":        "repeatable on OBJECT | FIELD_DEFINITION",
	"override":         "(from: String!, label: String) on FIELD_DEFINITION",
	"inaccessible":     "on FIELD_DEFINITION | OBJECT | INTERFACE | UNION | ENUM | ENUM_VALUE | SCALAR | INPUT_OBJECT | INPUT_FIELD_DEFINITION | ARGUMENT_DEFINITION",
	"interfaceObject":  "on OBJECT",
	"tag":              "(name: String!) repeatable on FIELD_DEFINITION | INTERFACE | OBJECT | UNION | ARGUMENT_DEFINITION | SCALAR | ENUM | ENUM_VALUE | INPUT_OBJECT | INPUT_FIELD_DEFINITION",
	"composeDirective": "(name: String!) repeatable on SCHEMA",
}

// Federation helper scalars use the same @link namespace and import rules
// as directives, but their names and aliases have no @ prefix.
var federationScalars = map[string][]string{
	"FieldSet":          {"key", "provides", "requires"},
	"Scope":             {"requiresScopes"},
	"Policy":            {"policy"},
	"ContextFieldValue": {"fromContext"},
}

func federationNames(sdl *ast.SchemaDocument) (map[string]string, string, error) {
	names := map[string]string{}
	namespace := ""
	minor := -1 // No federation link indicates Federation 1.
	available := func(name string) bool {
		if owners := federationScalars[name]; len(owners) > 0 {
			name = owners[0]
		}
		switch name {
		case "authenticated", "requiresScopes":
			return minor >= 5
		case "policy":
			return minor >= 6
		case "context", "fromContext":
			return minor >= 8
		case "cost", "listSize":
			return minor >= 9
		}
		return federationDirectives[name] != ""
	}
	root := "Query"
	for _, def := range slices.Concat(sdl.Schema, sdl.SchemaExtension) {
		for _, op := range def.OperationTypes {
			if op.Operation == ast.Query {
				root = op.Type
			}
		}
		for _, d := range def.Directives {
			if d.Name != "link" {
				continue
			}
			url := d.Arguments.ForName("url")
			if url == nil {
				return nil, "", errors.New("missing subgraph @link URL")
			}
			match := federationURL.FindStringSubmatch(url.Value.Raw)
			if match == nil {
				return nil, "", errors.New("unsupported subgraph @link URL")
			}
			if namespace != "" {
				return nil, "", errors.New("multiple federation links")
			}
			version, err := strconv.Atoi(match[1])
			if err != nil {
				return nil, "", errors.New("invalid federation version")
			}
			minor = version
			namespace = "federation"
			if as := d.Arguments.ForName("as"); as != nil {
				namespace = as.Value.Raw
				if !graphName.MatchString(namespace) {
					return nil, "", errors.New("invalid federation namespace")
				}
			}
			if imports := d.Arguments.ForName("import"); imports != nil {
				values, err := imports.Value.Value(nil)
				if err != nil {
					return nil, "", err
				}
				list, ok := values.([]any)
				if !ok {
					return nil, "", errors.New("expected a list of federation imports")
				}
				for _, v := range list {
					name, ok := v.(string)
					alias := name
					if !ok {
						obj, _ := v.(map[string]any)
						name, _ = obj["name"].(string)
						alias = name
						if as, present := obj["as"]; present {
							alias, _ = as.(string)
						}
					}
					if strings.HasPrefix(name, "@") && strings.HasPrefix(alias, "@") {
						name, alias = name[1:], alias[1:]
						if federationDirectives[name] == "" {
							return nil, "", fmt.Errorf("unknown federation directive %q", name)
						}
					} else if federationScalars[name] == nil {
						return nil, "", errors.New("expected a federation directive or scalar import")
					}
					if !available(name) || !graphName.MatchString(alias) || names[name] != "" {
						return nil, "", fmt.Errorf("invalid or unsupported federation import %q", name)
					}
					names[name] = alias
				}
			}
		}
	}
	if namespace == "" {
		names["FieldSet"] = "_FieldSet"
	}
	for name := range federationScalars {
		if available(name) && names[name] == "" {
			names[name] = namespace + "__" + name
		}
	}
	for name := range federationDirectives {
		if !available(name) {
			continue
		}
		if names[name] == "" {
			names[name] = name
			if namespace != "" {
				names[name] = namespace + "__" + name
			}
		}
	}
	if minor >= 5 {
		if err := validateAuthorization(sdl, names, minor); err != nil {
			return nil, "", err
		}
	}
	return names, root, nil
}

func prepareSubgraph(sdl *ast.SchemaDocument, document string) (*subgraph, error) {
	names, root, err := federationNames(sdl)
	if err != nil {
		return nil, err
	}
	sg := &subgraph{document: document, keys: map[string][]entityKey{}, contextName: names["context"], fromContextName: names["fromContext"]}
	// Federation 1 subgraphs may describe an entity entirely with extend type.
	defined := map[string]bool{}
	hasObject := false
	for _, def := range sdl.Definitions {
		defined[def.Name] = true
		if !def.BuiltIn && def.Kind == ast.Object {
			hasObject = true
		}
	}
	extensions := sdl.Extensions[:0]
	for _, ext := range sdl.Extensions {
		if !defined[ext.Name] && ext.Kind == ast.Object {
			sdl.Definitions = append(sdl.Definitions, ext)
			defined[ext.Name] = true
			hasObject = true
		} else {
			extensions = append(extensions, ext)
		}
	}
	sdl.Extensions = extensions
	if !hasObject {
		return nil, errors.New("a subgraph requires an object type")
	}
	for _, def := range slices.Concat(sdl.Definitions, sdl.Extensions) {
		if def.Kind != ast.Object {
			continue
		}
		for _, d := range def.Directives.ForNames(names["key"]) {
			fields := d.Arguments.ForName("fields")
			if fields == nil || fields.Value.Kind != ast.StringValue && fields.Value.Kind != ast.BlockValue {
				return nil, errors.New("@key requires a field set string")
			}
			q, err := parser.ParseQueryWithTokenLimit(&ast.Source{Input: "{" + fields.Value.Raw + "}"}, 2048)
			if err != nil || len(q.Operations) != 1 || len(q.Fragments) != 0 {
				return nil, fmt.Errorf("invalid @key on %s", def.Name)
			}
			a := d.Arguments.ForName("resolvable")
			sg.keys[def.Name] = append(sg.keys[def.Name], entityKey{fields: q.Operations[0].SelectionSet, resolvable: a == nil || a.Value.Raw != "false"})
		}
	}
	var extra strings.Builder
	extra.WriteString("scalar _Any\nscalar link__Import\nenum link__Purpose { SECURITY EXECUTION }\ntype _Service { sdl: String! }\ndirective @link(url: String!, as: String, for: link__Purpose, import: [link__Import]) repeatable on SCHEMA\n")
	var directives []string
	for scalar := range federationScalars {
		if alias := names[scalar]; alias != "" {
			directives = append(directives, "scalar "+alias+"\n")
		}
	}
	for name, signature := range federationDirectives {
		alias := names[name]
		if alias == "" {
			continue
		}
		for scalar, owners := range federationScalars {
			if slices.Contains(owners, name) {
				signature = fmt.Sprintf(signature, names[scalar])
			}
		}
		directives = append(directives, "directive @"+alias+" "+signature+"\n")
	}
	sort.Strings(directives)
	for _, d := range directives {
		extra.WriteString(d)
	}
	var entities []string
	for name, keys := range sg.keys {
		for _, key := range keys {
			if key.resolvable {
				entities = append(entities, name)
				break
			}
		}
	}
	if len(entities) > 0 {
		sort.Strings(entities)
		fmt.Fprintf(&extra, "union _Entity = %s\n", strings.Join(entities, " | "))
	}
	if defined[root] {
		extra.WriteString("extend ")
	}
	fmt.Fprintf(&extra, "type %s { _service: _Service! ", root)
	if len(entities) > 0 {
		extra.WriteString("_entities(representations: [_Any!]!): [_Entity]!")
	}
	extra.WriteString(" }")
	additions, err := parser.ParseSchema(&ast.Source{Name: "federation.graphql", Input: extra.String()})
	if err != nil {
		return nil, err
	}
	sdl.Merge(additions)
	return sg, nil
}

func (sg *subgraph) validateKeys(schema *ast.Schema) error {
	for name, keys := range sg.keys {
		for _, key := range keys {
			if !validKeyFields(schema, schema.Types[name], key.fields, 0) {
				return fmt.Errorf("invalid @key fields on %s", name)
			}
		}
		sg.keys[name] = slices.DeleteFunc(keys, func(k entityKey) bool { return !k.resolvable })
	}
	return nil
}

func validKeyFields(schema *ast.Schema, def *ast.Definition, set ast.SelectionSet, depth int) bool {
	if def == nil || depth > 128 {
		return false
	}
	for _, s := range set {
		f, ok := s.(*ast.Field)
		if !ok || f.Alias != f.Name || len(f.Arguments)+len(f.Directives) > 0 {
			return false
		}
		field := def.Fields.ForName(f.Name)
		if field == nil || field.Type.Elem != nil {
			return false
		}
		target := schema.Types[field.Type.Name()]
		if target == nil || target.IsLeafType() != (len(f.SelectionSet) == 0) {
			return false
		}
		if len(f.SelectionSet) > 0 && !validKeyFields(schema, target, f.SelectionSet, depth+1) {
			return false
		}
	}
	return len(set) > 0
}
