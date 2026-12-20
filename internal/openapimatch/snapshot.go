package openapimatch

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// schemaSnapshot keeps shared and recursive schemas as references. The rule
// carries only request definitions, so it remains usable after contract removal.
type schemaSnapshot struct {
	schemas   openapi3.Schemas
	dialect31 bool
}

func (s schemaSnapshot) ref(ref *openapi3.SchemaRef) *openapi3.SchemaRef {
	if ref == nil {
		return nil
	}
	var result openapi3.SchemaRef
	if ref.Ref != "" {
		name, local := strings.CutPrefix(ref.Ref, "#/components/schemas/")
		if s.dialect31 {
			// The resolved value includes constraints written beside $ref. Two
			// uses of one component can therefore have different effective schemas.
			raw, _ := json.Marshal(ref)
			name = fmt.Sprintf("schema.%x", sha256.Sum256(raw))
		} else if !local || strings.Contains(name, "/") {
			name = fmt.Sprintf("schema.%x", sha256.Sum256([]byte(ref.Ref)))
		}
		result.Ref = "#/components/schemas/" + name
		if _, exists := s.schemas[name]; exists {
			return &result
		}
		s.schemas[name] = &openapi3.SchemaRef{}
		defer func() { s.schemas[name].Value = result.Value }()
	}
	value := *ref.Value
	value.Description, value.Example, value.ExternalDocs, value.Extensions = "", nil, nil, nil
	value.OneOf, value.AnyOf, value.AllOf = s.refs(value.OneOf), s.refs(value.AnyOf), s.refs(value.AllOf)
	value.Not, value.Items = s.ref(value.Not), s.ref(value.Items)
	value.AdditionalProperties.Schema = s.ref(value.AdditionalProperties.Schema)
	value.Properties = s.children(value.Properties)
	if s.dialect31 {
		value.Examples = nil
		value.PrefixItems = s.refs(value.PrefixItems)
		value.Contains, value.PropertyNames, value.ContentSchema = s.ref(value.Contains), s.ref(value.PropertyNames), s.ref(value.ContentSchema)
		value.If, value.Then, value.Else = s.ref(value.If), s.ref(value.Then), s.ref(value.Else)
		value.UnevaluatedItems.Schema = s.ref(value.UnevaluatedItems.Schema)
		value.UnevaluatedProperties.Schema = s.ref(value.UnevaluatedProperties.Schema)
		value.PatternProperties, value.DependentSchemas, value.Defs = s.children(value.PatternProperties), s.children(value.DependentSchemas), s.children(value.Defs)
	}
	result.Value = &value
	return &result
}

func (s schemaSnapshot) children(src openapi3.Schemas) openapi3.Schemas {
	if src == nil {
		return nil
	}
	out := make(openapi3.Schemas, len(src))
	for name, child := range src {
		out[name] = s.ref(child)
	}
	return out
}

func (s schemaSnapshot) refs(refs openapi3.SchemaRefs) openapi3.SchemaRefs {
	out := make(openapi3.SchemaRefs, len(refs))
	for i, ref := range refs {
		out[i] = s.ref(ref)
	}
	return out
}

func (s schemaSnapshot) content(content openapi3.Content) openapi3.Content {
	out := make(openapi3.Content, len(content))
	for name, media := range content {
		copy := &openapi3.MediaType{Schema: s.ref(media.Schema)}
		if len(media.Encoding) > 0 {
			copy.Encoding = make(map[string]*openapi3.Encoding, len(media.Encoding))
			for k, e := range media.Encoding {
				copy.Encoding[k] = &openapi3.Encoding{Style: e.Style, Explode: e.Explode, ContentType: e.ContentType, AllowReserved: e.AllowReserved}
			}
		}
		out[name] = copy
	}
	return out
}

func New(version, path, method string, item *openapi3.PathItem, checkParameters bool) (*Rule, error) {
	s := schemaSnapshot{schemas: openapi3.Schemas{}, dialect31: strings.HasPrefix(version, "3.1.")}
	original := item.GetOperation(method)
	op := &openapi3.Operation{Responses: openapi3.NewResponses(openapi3.WithName("default", openapi3.NewResponse().WithDescription("")))}
	if b := original.RequestBody; b != nil {
		op.RequestBody = &openapi3.RequestBodyRef{Value: &openapi3.RequestBody{Required: b.Value.Required, Content: s.content(b.Value.Content)}}
	}
	// Operation parameters take precedence over inherited declarations.
	for _, group := range []openapi3.Parameters{original.Parameters, item.Parameters} {
		for _, ref := range group {
			p := ref.Value
			if op.Parameters.GetByInAndName(p.In, p.Name) != nil {
				continue
			}
			if p.In == "header" {
				switch http.CanonicalHeaderKey(p.Name) {
				case "Authorization", "Content-Type", "Accept":
					continue
				}
			}
			if checkParameters {
				field := *p
				field.Description, field.Examples, field.Example, field.Extensions = "", nil, nil, nil
				field.Schema, field.Content = s.ref(p.Schema), s.content(p.Content)
				op.Parameters = append(op.Parameters, &openapi3.ParameterRef{Value: &field})
			} else if p.In == "path" {
				// The body-only rule needs the path template but does not constrain its values.
				op.Parameters = append(op.Parameters, &openapi3.ParameterRef{Value: openapi3.NewPathParameter(p.Name).WithSchema(openapi3.NewStringSchema())})
			}
		}
	}
	p := &openapi3.PathItem{}
	p.SetOperation(method, op)
	doc := &openapi3.T{OpenAPI: version, Info: &openapi3.Info{Title: "Request matcher", Version: "1"}, Paths: openapi3.NewPaths(openapi3.WithPath(path, p)), Components: &openapi3.Components{Schemas: s.schemas}}
	data, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	rule := &Rule{Document: data, CheckParameters: checkParameters}
	return rule, rule.compile()
}
