package rest

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"

	"SuperStub/internal/domain/models"
)

// A saved contract can describe multiple outcomes of a single operation.
func (c *importComponents) contractOperationStubs(project int, method, path string, inherited json.RawMessage, op importOperation, budget *int) ([]models.RestStub, error) {
	var statuses []int
	for code := range op.Responses {
		n, err := strconv.Atoi(code)
		if err == nil && n >= 100 && n <= 599 && strconv.Itoa(n) == code {
			statuses = append(statuses, n)
		}
	}
	if len(statuses) == 0 {
		return c.operationStubs(project, method, path, inherited, op, budget)
	}
	sort.Slice(statuses, func(i, j int) bool {
		a, b := statuses[i], statuses[j]
		if (a/100 == 2) != (b/100 == 2) {
			return a/100 == 2
		}
		return a < b
	})
	var result []models.RestStub
	priorities := map[string]int32{}
	for _, status := range statuses {
		response, err := readImportComponent(op.Responses[strconv.Itoa(status)], "responses", c.Responses, &c.resolvedResponses)
		if err != nil {
			return nil, err
		}
		var mediaTypes []string
		for media := range response.Content {
			mediaTypes = append(mediaTypes, media)
		}
		sort.Strings(mediaTypes)
		if len(mediaTypes) == 0 {
			mediaTypes = []string{"application/json"}
		}
		for index, media := range mediaTypes {
			examples, err := c.mediaExamples(response.Content[media], path, method, status, media)
			if err != nil {
				return nil, err
			}
			stubs, err := c.exampleStubs(project, method, path, inherited, op, status, media, examples, budget)
			if err != nil {
				return nil, err
			}
			for _, stub := range stubs {
				if status != statuses[0] || index > 0 {
					stub.Name += fmt.Sprintf(" [%d %s]", status, media)
				}
				if index > 0 {
					setContractHeader(&stub, "Accept", models.StringMatcher{EqualTo: &media, CaseInsensitive: true})
				}
				if status == 304 {
					conditionalPriority := int32(4)
					stub.Priority = &conditionalPriority
					tag := "12345"
					setContractHeader(&stub, "If-None-Match", models.StringMatcher{EqualTo: &tag})
					stub.Type, stub.ResponseBody = "text", ""
				}
				// Indistinguishable examples remain individually editable in the project.
				key := importRouteKey(stub)
				priority := stub.EffectivePriority() + priorities[key]
				priorities[key]++
				stub.Priority = &priority
				result = append(result, stub)
			}
		}
	}
	return result, nil
}

func setContractHeader(stub *models.RestStub, name string, rule models.StringMatcher) {
	if stub.RequestConditions == nil {
		stub.RequestConditions = &models.RequestConditions{}
	}
	if stub.RequestConditions.Headers == nil {
		stub.RequestConditions.Headers = map[string]models.StringMatcher{}
	}
	stub.RequestConditions.Headers[name] = rule
}
