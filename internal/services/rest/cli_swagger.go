package rest

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/getkin/kin-openapi/openapi3"
)

// kin-openapi translates schemas and local references but does not transfer
// Swagger's response-level examples to the corresponding media types.
func copySwaggerExamples(source *openapi2.Response, target *openapi3.ResponseRef) {
	if source.Ref != "" || len(source.Examples) == 0 {
		return
	}
	if target.Value.Content == nil {
		target.Value.Content = openapi3.Content{}
	}
	for media, example := range source.Examples {
		entry := target.Value.Content[media]
		if entry == nil {
			entry = openapi3.NewMediaType()
			target.Value.Content[media] = entry
		}
		entry.Example = example
	}
}

func convertSwagger(data []byte) (out []byte, err error) {
	// The converter dereferences nested definitions and parameters assuming
	// that the caller supplied a valid document. Reject malformed null entries.
	defer func() {
		if recover() != nil {
			out = nil
			err = errors.New("malformed Swagger document")
		}
	}()
	var spec openapi2.T
	if json.Unmarshal(data, &spec) != nil || spec.Swagger != "2.0" || len(spec.Paths) == 0 {
		return nil, errors.New("expected Swagger 2.0 with paths")
	}
	base := strings.TrimSuffix(spec.BasePath, "/")
	if base != "" && (!strings.HasPrefix(base, "/") || strings.ContainsAny(base, "?#")) {
		return nil, errors.New("invalid Swagger basePath")
	}
	for _, path := range spec.Paths {
		for _, op := range path.Operations() {
			if len(op.Produces) == 0 {
				op.Produces = spec.Produces
			}
		}
	}
	// The default loader rejects external references.
	doc, err := openapi2conv.ToV3(&spec)
	if err != nil {
		return nil, err
	}
	for name, res := range spec.Responses {
		copySwaggerExamples(res, doc.Components.Responses[name])
	}
	paths := openapi3.NewPaths()
	for name, path := range spec.Paths {
		if !strings.HasPrefix(name, "/") {
			return nil, errors.New("expected absolute Swagger paths")
		}
		converted := doc.Paths.Value(name)
		for method, op := range path.Operations() {
			responses := converted.GetOperation(method).Responses
			for code, res := range op.Responses.Map() {
				copySwaggerExamples(res, responses.Value(code))
			}
		}
		paths.Set(base+name, converted)
	}
	doc.Paths = paths
	return json.Marshal(doc)
}
