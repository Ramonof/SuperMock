// Package graphql compares executable operations in GraphQL documents without a schema.
package graphql

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"sort"

	"github.com/wundergraph/graphql-go-tools/v2/pkg/ast"
	"github.com/wundergraph/graphql-go-tools/v2/pkg/astparser"
)

type Matcher struct {
	source string
	doc    *ast.Document
}

func parse(source string) (*ast.Document, error) {
	if len(source) == 0 || len(source) > 64<<10 {
		return nil, errors.New("GraphQL query must contain 1 to 65536 bytes")
	}
	doc, report := astparser.ParseGraphqlDocumentString(source)
	if report.HasErrors() {
		return nil, errors.New(report.Error())
	}
	if len(doc.OperationDefinitions) == 0 {
		return nil, errors.New("GraphQL query must contain an operation")
	}
	return &doc, nil
}

func (m *Matcher) UnmarshalJSON(data []byte) error {
	var source string
	if err := json.Unmarshal(data, &source); err != nil {
		return err
	}
	parsed, err := NewMatcher(source)
	if err == nil {
		*m = *parsed
	}
	return err
}

func NewMatcher(source string) (*Matcher, error) {
	doc, err := parse(source)
	if err != nil {
		return nil, err
	}
	return &Matcher{source, doc}, nil
}

func (m Matcher) MarshalJSON() ([]byte, error) { return json.Marshal(m.source) }

type Request struct {
	name      string
	key       string
	variables map[string]any
}

func ReadRequest(r *http.Request, body []byte) *Request {
	query, name, vars, err := readOperation(r, body)
	if err != nil {
		return nil
	}
	doc, err := parse(query)
	if err != nil {
		return nil
	}
	if name == "" && len(doc.OperationDefinitions) == 1 {
		name = doc.Input.ByteSliceString(doc.OperationDefinitions[0].Name)
	} else if name == "" {
		return nil
	}
	key, ok := operationKey(doc, name, vars)
	if !ok {
		return nil
	}
	return &Request{name, key, vars}
}

func readOperation(r *http.Request, body []byte) (string, string, map[string]any, error) {
	var envelope struct {
		Query         string
		OperationName string
		Variables     json.RawMessage
	}
	if r.Method == http.MethodGet {
		q := r.URL.Query()
		envelope.Query = q.Get("query")
		envelope.OperationName = q.Get("operationName")
		envelope.Variables = []byte(q.Get("variables"))
	} else if json.Unmarshal(body, &envelope) != nil {
		return "", "", nil, errors.New("expected a GraphQL JSON request")
	}
	var vars map[string]any
	if len(envelope.Variables) != 0 {
		if !json.Valid(envelope.Variables) {
			return "", "", nil, errors.New("invalid GraphQL variables")
		}
		decoder := json.NewDecoder(bytes.NewReader(envelope.Variables))
		decoder.UseNumber()
		if decoder.Decode(&vars) != nil {
			return "", "", nil, errors.New("GraphQL variables must be an object")
		}
	}
	return envelope.Query, envelope.OperationName, vars, nil
}

func (m *Matcher) Matches(request *Request) bool {
	if request == nil || m.doc == nil {
		return false
	}
	key, ok := operationKey(m.doc, request.name, request.variables)
	return ok && key == request.key
}

// Length-prefixed components keep arbitrary scalar values and nested node hashes distinct.
func digest(tag string, parts ...string) string {
	h := sha256.New()
	h.Write([]byte(tag))
	h.Write([]byte{0})
	var size [8]byte
	for _, part := range parts {
		binary.BigEndian.PutUint64(size[:], uint64(len(part)))
		h.Write(size[:])
		h.Write([]byte(part))
	}
	return string(h.Sum(nil))
}

type comparison struct {
	*ast.Document
	variables    map[string]string
	fragments    map[string]int
	fragmentKeys map[string]string
	invalid      bool
}

func operationKey(doc *ast.Document, name string, vars map[string]any) (string, bool) {
	var op *ast.OperationDefinition
	for i := range doc.OperationDefinitions {
		candidate := &doc.OperationDefinitions[i]
		if doc.Input.ByteSliceString(candidate.Name) == name {
			if op != nil {
				return "", false
			}
			op = candidate
		}
	}
	if op == nil {
		return "", false
	}
	c := comparison{Document: doc, variables: map[string]string{}, fragments: map[string]int{}, fragmentKeys: map[string]string{}}
	for i, frag := range doc.FragmentDefinitions {
		key := doc.Input.ByteSliceString(frag.Name)
		if _, exists := c.fragments[key]; exists {
			return "", false
		}
		c.fragments[key] = i
	}
	for _, ref := range op.VariableDefinitions.Refs {
		n := doc.VariableDefinitionNameString(ref)
		if _, exists := c.variables[n]; exists {
			return "", false
		}
		def := doc.VariableDefinitions[ref]
		if v, exists := vars[n]; exists {
			c.variables[n] = c.jsonValue(v, 0)
		} else if def.DefaultValue.IsDefined {
			c.variables[n] = c.value(def.DefaultValue.Value, 0)
		} else {
			c.variables[n] = digest("null")
		}
	}
	key := digest(op.OperationType.Name(), c.directives(op.Directives), c.selections(op.SelectionSet, 0, op.OperationType == ast.OperationTypeMutation))
	return key, !c.invalid
}

func (c *comparison) jsonValue(v any, depth int) string {
	if depth > 128 {
		c.invalid = true
		return ""
	}
	switch v := v.(type) {
	case nil:
		return digest("null")
	case string:
		return digest("string", v)
	case bool:
		if v {
			return digest("true")
		}
		return digest("false")
	case json.Number:
		return digest("number", string(v))
	case []any:
		var items []string
		for _, item := range v {
			items = append(items, c.jsonValue(item, depth+1))
		}
		return digest("list", items...)
	case map[string]any:
		var fields []string
		for k, item := range v {
			fields = append(fields, digest("entry", k, c.jsonValue(item, depth+1)))
		}
		sort.Strings(fields)
		return digest("object", fields...)
	}
	c.invalid = true
	return ""
}

func (c *comparison) value(v ast.Value, depth int) string {
	if depth > 128 {
		c.invalid = true
		return ""
	}
	switch v.Kind {
	case ast.ValueKindVariable:
		key, ok := c.variables[c.VariableValueNameString(v.Ref)]
		if !ok {
			c.invalid = true
		}
		return key
	case ast.ValueKindEnum:
		return digest("enum", c.EnumValueNameString(v.Ref))
	case ast.ValueKindList:
		var items []string
		for _, ref := range c.ListValues[v.Ref].Refs {
			items = append(items, c.value(c.Values[ref], depth+1))
		}
		return digest("list", items...)
	case ast.ValueKindObject:
		var fields []string
		for _, ref := range c.ObjectValues[v.Ref].Refs {
			fields = append(fields, digest("entry", c.ObjectFieldNameString(ref), c.value(c.ObjectFields[ref].Value, depth+1)))
		}
		sort.Strings(fields)
		return digest("object", fields...)
	}
	data, err := c.ValueToJSON(v)
	var scalar any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err != nil || decoder.Decode(&scalar) != nil {
		c.invalid = true
		return ""
	}
	return c.jsonValue(scalar, depth)
}

func (c *comparison) arguments(list ast.ArgumentList) string {
	var parts []string
	for _, ref := range list.Refs {
		parts = append(parts, digest("argument", c.ArgumentNameString(ref), c.value(c.Arguments[ref].Value, 0)))
	}
	sort.Strings(parts)
	return digest("arguments", parts...)
}

func (c *comparison) directives(list ast.DirectiveList) string {
	var parts []string
	for _, ref := range list.Refs {
		parts = append(parts, digest("directive", c.DirectiveNameString(ref), c.arguments(c.Directives[ref].Arguments)))
	}
	return digest("directives", parts...)
}

func (c *comparison) selections(ref, depth int, ordered bool) string {
	if depth > 128 {
		c.invalid = true
		return ""
	}
	var parts []string
	for _, selection := range c.SelectionSets[ref].SelectionRefs {
		s := c.Selections[selection]
		switch s.Kind {
		case ast.SelectionKindField:
			f := c.Fields[s.Ref]
			var child string
			if f.HasSelections {
				child = c.selections(f.SelectionSet, depth+1, false)
			}
			parts = append(parts, digest("field", c.FieldAliasOrNameString(s.Ref), c.FieldNameString(s.Ref), c.arguments(f.Arguments), c.directives(f.Directives), child))
		case ast.SelectionKindInlineFragment:
			f := c.InlineFragments[s.Ref]
			parts = append(parts, digest("inline", c.InlineFragmentTypeConditionNameString(s.Ref), c.directives(f.Directives), c.selections(f.SelectionSet, depth+1, ordered)))
		case ast.SelectionKindFragmentSpread:
			f := c.FragmentSpreads[s.Ref]
			key := c.fragment(c.Input.ByteSliceString(f.FragmentName), depth+1, ordered)
			parts = append(parts, digest("spread", c.directives(f.Directives), key))
		}
	}
	if !ordered {
		sort.Strings(parts)
	}
	return digest("selections", parts...)
}

func (c *comparison) fragment(name string, depth int, ordered bool) string {
	cacheKey := name
	if ordered {
		cacheKey = "!" + name
	}
	if key, exists := c.fragmentKeys[cacheKey]; exists {
		if key == "" {
			c.invalid = true
		}
		return key
	}
	ref, exists := c.fragments[name]
	if !exists {
		c.invalid = true
		return ""
	}
	c.fragmentKeys[cacheKey] = ""
	f := c.FragmentDefinitions[ref]
	key := digest("fragment", c.ResolveTypeNameString(f.TypeCondition.Type), c.directives(f.Directives), c.selections(f.SelectionSet, depth, ordered))
	c.fragmentKeys[cacheKey] = key
	return key
}
