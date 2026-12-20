package rest

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"sort"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/openapimatch"
)

// User-authored examples added to a projected media type are still eligible.
func (entry importMedia) prototypeOnly() bool {
	if !entry.Prototype || len(entry.Example) != 0 {
		return false
	}
	for _, raw := range entry.Examples {
		var example importExample
		if err := json.Unmarshal(raw, &example); err != nil || !example.Prototype {
			return false
		}
	}
	return true
}

// A saved contract can describe multiple outcomes of a single operation.
func (c *importComponents) contractOperationStubs(project int, method, path string, inherited json.RawMessage, op importOperation, budget *int) ([]models.RestStub, error) {
	statuses := contractResponseStatuses(op.Responses)
	if len(statuses) == 0 {
		return nil, fmt.Errorf("operation requires an HTTP response code, class, or default")
	}
	var result []models.RestStub
	fallbackIndex := -1
	priorities := map[string]int32{}
	for _, outcome := range statuses {
		status := outcome.code
		response, err := readImportComponent(op.Responses[outcome.key], "responses", c.Responses, &c.resolvedResponses)
		if err != nil {
			return nil, err
		}
		if response.Prototype && len(response.Content) == 0 {
			continue
		}
		headers, err := c.contractResponseHeaders(path, method, outcome.key, response)
		if err != nil {
			return nil, err
		}
		var mediaTypes []string
		for media, entry := range response.Content {
			if entry.prototypeOnly() {
				continue
			}
			mediaTypes = append(mediaTypes, media)
		}
		sort.Strings(mediaTypes)
		if len(mediaTypes) == 0 {
			if response.Prototype {
				continue
			}
			mediaTypes = []string{"application/json"}
		}
		var requestError *openapimatch.Rule
		if outcome.key == "422" || outcome.key == "400" {
			item, err := c.schemaPath(path)
			if err != nil {
				return nil, err
			}
			requestError, err = openapimatch.New(c.schemaDocument.OpenAPI, path, method, item, outcome.key == "400")
			if err != nil {
				return nil, err
			}
			*budget += len(requestError.Document)
			for _, previousMedia := range mediaTypes {
				named := response.Content[previousMedia].Examples
				if len(named) == 0 {
					requestError.PreviousExampleKeys = append(requestError.PreviousExampleKeys, *openAPISourceKey(path, method, outcome.key, previousMedia, ""))
				}
				for _, name := range slices.Sorted(maps.Keys(named)) {
					requestError.PreviousExampleKeys = append(requestError.PreviousExampleKeys, *openAPISourceKey(path, method, outcome.key, previousMedia, name))
				}
			}
			mediaTypes = mediaTypes[:1]
		}
		negotiate := len(mediaTypes) > 1 && models.ConcreteMediaTypes(mediaTypes)
		if negotiate {
			if headers == nil {
				headers = map[string]string{}
			}
			headers["Vary"] = varyAccept(headers["Vary"])
		}
		for index, media := range mediaTypes {
			examples, err := c.mediaExamples(response.Content[media], path, method, outcome.key, media)
			if err != nil {
				return nil, err
			}
			if requestError != nil {
				chosen := examples[rand.IntN(len(examples))]
				examples = []namedImportExample{{importExample: &importExample{Value: chosen.Value}}}
			}
			stubs, err := c.exampleStubs(project, method, path, inherited, op, status, outcome.key, media, examples, budget)
			if err != nil {
				return nil, err
			}
			if len(headers) > 0 || len(response.Content) == 0 {
				if headers == nil {
					headers = make(map[string]string)
				}
				if len(response.Content) > 0 {
					headers["Content-Type"] = media
				}
				encoded, err := json.Marshal(headers)
				if err != nil {
					return nil, err
				}
				if len(encoded) > (32<<20-*budget)/len(stubs) {
					return nil, errExpandedExamples
				}
				*budget += len(encoded) * len(stubs)
				for i := range stubs {
					stubs[i].ResponseHeaders = string(encoded)
				}
			}
			for _, stub := range stubs {
				if outcome != statuses[0] || index > 0 {
					stub.Name += fmt.Sprintf(" [%s %s]", outcome.key, media)
				}
				if requestError != nil {
					priority := int32(4)
					if outcome.key == "400" {
						if requestError.HasParameters() {
							priority = 3
						} else if _, both := op.Responses["422"]; both {
							priority = 5
						}
					}
					stub.Priority = &priority
					stub.RequestConditions = &models.RequestConditions{OpenAPIRequestError: requestError}
				}
				if negotiate {
					if stub.RequestConditions == nil {
						stub.RequestConditions = &models.RequestConditions{}
					}
					rule := &models.PreferredMedia{Available: mediaTypes, Selected: media}
					stub.RequestConditions.PreferredMedia = rule
					payload, _ := json.Marshal(rule)
					*budget += len(payload)
					if *budget > 32<<20 {
						return nil, errExpandedExamples
					}
				} else if index > 0 {
					setContractHeader(&stub, "Accept", models.StringMatcher{EqualTo: &media, CaseInsensitive: true})
				}
				if outcome.key == "304" {
					conditionalPriority := int32(4)
					stub.Priority = &conditionalPriority
					tag := "12345"
					setContractHeader(&stub, "If-None-Match", models.StringMatcher{EqualTo: &tag})
				}
				if len(response.Content) == 0 || method == "HEAD" || status < 200 || status == 204 || status == 205 || status == 304 {
					stub.Type, stub.ResponseBody = "text", ""
				}
				// Indistinguishable examples remain individually editable in the project.
				key := importRouteKey(stub)
				priority := stub.EffectivePriority() + priorities[key]
				priorities[key]++
				stub.Priority = &priority
				if c.generateDefaults && fallbackIndex == -1 && status/100 == 2 && outcome.key != "default" {
					fallbackIndex = len(result)
				}
				result = append(result, stub)
			}
		}
	}
	if fallbackIndex >= 0 {
		fallback, err := c.defaultStub(path, method, result[fallbackIndex], budget)
		if err != nil {
			return nil, err
		}
		result = append(result, fallback)
	}
	return result, nil
}

func varyAccept(vary string) string {
	for _, field := range strings.Split(vary, ",") {
		field = strings.TrimSpace(field)
		if field == "*" || strings.EqualFold(field, "Accept") {
			return vary
		}
	}
	if vary == "" {
		return "Accept"
	}
	return vary + ", Accept"
}

type contractStatus struct {
	key  string
	code int
}

func contractResponseStatuses(responses map[string]json.RawMessage) []contractStatus {
	var result []contractStatus
	for key := range responses {
		code, err := strconv.Atoi(key)
		if err == nil && code >= 100 && code <= 599 && strconv.Itoa(code) == key {
			result = append(result, contractStatus{key, code})
		}
	}
	// A class covers only codes without an exact response. The default covers
	// only classes and codes that do not have a declaration of their own.
	for _, class := range []int{2, 3, 4, 5, 1} {
		key := strconv.Itoa(class) + "XX"
		if _, ok := responses[key]; !ok {
			continue
		}
		for code := class * 100; code < (class+1)*100; code++ {
			if _, used := responses[strconv.Itoa(code)]; !used {
				result = append(result, contractStatus{key, code})
				break
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if (a.code/100 == 2) != (b.code/100 == 2) {
			return a.code/100 == 2
		}
		if (a.key == strconv.Itoa(a.code)) != (b.key == strconv.Itoa(b.code)) {
			return a.key == strconv.Itoa(a.code)
		}
		return a.code < b.code
	})
	if _, ok := responses["default"]; ok {
		for _, class := range []int{2, 5, 4, 3, 1} {
			if _, covered := responses[strconv.Itoa(class)+"XX"]; covered {
				continue
			}
			for code := class * 100; code < (class+1)*100; code++ {
				if _, used := responses[strconv.Itoa(code)]; !used {
					return append(result, contractStatus{"default", code})
				}
			}
		}
	}
	return result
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
