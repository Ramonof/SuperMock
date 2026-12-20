package rest

import (
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/openapimatch"
)

// One fallback per operation. Keep its identity through response/example
// changes, independently of the generated stubs for specific parameter values.
func (c *importComponents) defaultStub(path, method string, stub models.RestStub, budget *int) (models.RestStub, error) {
	item, err := c.schemaPath(path)
	if err != nil {
		return models.RestStub{}, err
	}
	op := item.GetOperation(method)
	stub.Path, stub.QueryParams = path, "{}"
	stub.Name = op.OperationID
	if stub.Name == "" {
		stub.Name = method + " " + path
	}
	stub.Name += " [fallback]"
	stub.OpenAPISourceKey = openAPISourceKey(path, method, "x-supermock-default", "", "")
	stub.OpenAPIGroupKey = stub.OpenAPISourceKey
	// Leave room for additional explicit examples ahead of this catch-all.
	priority := int32(1000000)
	stub.Priority = &priority
	stub.RequestConditions = nil
	if strings.Contains(path, "{") || path == "/" {
		rule, err := models.NewPathTemplateURL(path, nil)
		if err != nil {
			return models.RestStub{}, err
		}
		stub.RequestConditions = &models.RequestConditions{URL: rule}
	}
	if op.RequestBody != nil {
		for _, media := range op.RequestBody.Value.Content {
			if media.Schema == nil {
				continue
			}
			rule, err := openapimatch.New(c.schemaDocument.OpenAPI, path, method, item, false)
			if err != nil {
				return models.RestStub{}, err
			}
			if stub.RequestConditions == nil {
				stub.RequestConditions = &models.RequestConditions{}
			}
			stub.RequestConditions.OpenAPIValidBody = rule
			*budget += len(rule.Document)
			break
		}
	}
	*budget += len(stub.Name) + len(path) + len(stub.ResponseBody) + len(stub.ResponseHeaders)
	if *budget > 32<<20 {
		return models.RestStub{}, errExpandedExamples
	}
	return stub, nil
}
