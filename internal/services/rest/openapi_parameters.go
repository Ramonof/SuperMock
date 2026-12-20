package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/getkin/kin-openapi/openapi3"
)

type importParameter struct {
	Style    string                     `json:"style"`
	Explode  *bool                      `json:"explode"`
	Name     string                     `json:"name"`
	In       string                     `json:"in"`
	Required bool                       `json:"required"`
	Example  json.RawMessage            `json:"example"`
	Examples map[string]json.RawMessage `json:"examples"`
}

type importOperation struct {
	Variants    []openAPIVariant           `json:"x-supermock-variants"`
	OperationID string                     `json:"operationId"`
	Responses   map[string]json.RawMessage `json:"responses"`
	Parameters  []json.RawMessage          `json:"parameters"`
}

func (c *importComponents) routeParameters(pathParameters json.RawMessage, operation []json.RawMessage) (map[string]map[string]*importParameter, error) {
	var inherited []json.RawMessage
	if pathParameters != nil {
		if err := json.Unmarshal(pathParameters, &inherited); err != nil {
			return nil, err
		}
	}
	result := map[string]map[string]*importParameter{}
	for _, raw := range append(inherited, operation...) {
		param, err := readImportComponent(raw, "parameters", c.Parameters, &c.resolvedParameters)
		if err != nil {
			return nil, err
		}
		if param.Name == "" || param.In == "" {
			return nil, errors.New("OpenAPI parameter needs a name and location")
		}
		if result[param.Name] == nil {
			result[param.Name] = map[string]*importParameter{}
		}
		result[param.Name][param.In] = param
	}
	return result, nil
}

func (c *importComponents) parameterSample(path, method string, param *importParameter) (json.RawMessage, error) {
	item, err := c.schemaPath(path)
	if err != nil {
		return nil, err
	}
	op := item.GetOperation(method)
	if op == nil {
		return nil, errors.New("parameter operation missing from schema document")
	}
	def := op.Parameters.GetByInAndName(param.In, param.Name)
	if def == nil {
		def = item.Parameters.GetByInAndName(param.In, param.Name)
	}
	return c.sampleParameter(param, def)
}

func (c *importComponents) sampleParameter(param *importParameter, def *openapi3.Parameter) (json.RawMessage, error) {
	literal := param.Example
	if len(param.Examples) > 0 {
		if literal != nil {
			return nil, errors.New("provide either example or examples for a parameter")
		}
		names := make([]string, 0, len(param.Examples))
		for name := range param.Examples {
			names = append(names, name)
		}
		sort.Strings(names)
		example, err := readImportComponent(param.Examples[names[0]], "examples", c.Examples, &c.resolvedExamples)
		if err != nil {
			return nil, err
		}
		literal = example.Value
		if literal == nil {
			return nil, errors.New("parameter example requires an inline value")
		}
	}
	if def == nil || def.Schema == nil || def.Schema.Value == nil {
		if literal != nil {
			return literal, nil
		}
		return nil, fmt.Errorf("parameter %q needs a schema or example", param.Name)
	}
	if literal != nil {
		dec := json.NewDecoder(bytes.NewReader(literal))
		dec.UseNumber()
		var value any
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		remaining := maxSampleNodes
		if err := checkSampleSchema(def.Schema.Value, map[*openapi3.Schema]bool{}, &remaining); err != nil {
			return nil, err
		}
		if err := validateSampleSchema(def.Schema.Value, c.schemaDocument.IsOpenAPI31OrLater()); err != nil {
			return nil, err
		}
		if err := def.Schema.Value.VisitJSON(value, sampleOptions(c.schemaDocument.IsOpenAPI31OrLater())...); err != nil {
			return nil, fmt.Errorf("example does not satisfy the schema for %q", param.Name)
		}
		return literal, nil
	}
	budget := sampleBudget{dialect31: c.schemaDocument.IsOpenAPI31OrLater(), requestParameter: param.In != ""}
	return budget.example(def.Schema.Value, param.Name)
}

func (c *importComponents) setExampleRoute(stub *models.RestStub, path, method string, values map[string]json.RawMessage, parameters map[string]map[string]*importParameter) error {
	query := exampleQuery{single: map[string]string{}, multi: map[string]models.StringMatcher{}}
	headers := map[string]models.StringMatcher{}
	cookies := map[string]models.StringMatcher{}
	var replacements []string
	expandedSize := int64(len(path))
	for key := range values {
		if p := parameters[key]; p["path"] == nil && p["query"] == nil && (!c.contractGeneration || p["header"] == nil && p["cookie"] == nil) {
			if c.contractGeneration {
				return fmt.Errorf("unknown path, query, header or cookie parameter %q", key)
			}
			return fmt.Errorf("unknown path or query parameter %q", key)
		}
	}
	for key, locations := range parameters {
		for _, p := range locations {
			if c.contractGeneration && (p.In == "header" || p.In == "cookie") {
				if p.In == "header" {
					switch http.CanonicalHeaderKey(key) {
					case "Accept", "Authorization", "Content-Type":
						continue
					}
				}
				if !p.Required && values[key] == nil {
					continue
				}
			} else if p.In != "path" && (p.In != "query" || !p.Required) {
				continue
			}
			raw := values[key]
			if raw == nil {
				if !c.generateParameters {
					continue
				}
				var err error
				raw, err = c.parameterSample(path, method, p)
				if err != nil {
					return fmt.Errorf("generate %s parameter %q: %w", p.In, key, err)
				}
			}
			if p.In == "header" {
				value, err := serializeHeaderParameter(p, raw)
				if err != nil {
					return fmt.Errorf("header parameter %q: %w", key, err)
				}
				name := http.CanonicalHeaderKey(key)
				if _, exists := headers[name]; exists {
					return fmt.Errorf("duplicate generated header %q", name)
				}
				headers[name] = models.StringMatcher{EqualTo: &value}
				continue
			}
			if p.In == "cookie" {
				value, err := serializeCookieParameter(p, raw)
				if err != nil {
					return fmt.Errorf("cookie parameter %q: %w", key, err)
				}
				cookies[key] = models.StringMatcher{EqualTo: &value}
				continue
			}
			if p.In == "query" {
				if err := query.addParameter(p, raw); err != nil {
					return fmt.Errorf("query parameter %q: %w", key, err)
				}
				continue
			}
			value, err := serializePathParameter(p, raw)
			if err != nil {
				return fmt.Errorf("path parameter %q: %w", key, err)
			}
			token := "{" + key + "}"
			if !strings.Contains(path, token) || value == "" || value == "." || value == ".." {
				return fmt.Errorf("invalid path substitution for %q", key)
			}
			expandedSize += int64(strings.Count(path, token)) * int64(len(value)-len(token))
			replacements = append(replacements, token, value)
		}
	}
	if len(replacements) > 0 {
		if expandedSize > maxExamplePath {
			return errExamplePathSize
		}
		path = strings.NewReplacer(replacements...).Replace(path)
	}
	if c.generateParameters && strings.ContainsAny(path, "{}") {
		return errors.New("generated route contains an undeclared path parameter")
	}
	encoded, _ := json.Marshal(query.single)
	stub.Path, stub.QueryParams = path, string(encoded)
	stub.RequestConditions = nil
	var urlRule *models.URLCondition
	if len(replacements) > 0 && strings.ContainsAny(path, "%,;={}") {
		var err error
		urlRule, err = models.NewPathTemplateURL(path, nil)
		if err != nil {
			return err
		}
	}
	if len(query.multi) > 0 || len(headers) > 0 || len(cookies) > 0 || urlRule != nil {
		stub.RequestConditions = &models.RequestConditions{QueryParameters: query.multi, Headers: headers, Cookies: cookies, URL: urlRule}
	}
	return nil
}

var errExpandedExamples = errors.New("expanded OpenAPI examples exceed 32 MiB")

func (c *importComponents) operationStubs(project int, method, path string, inherited json.RawMessage, op importOperation, exampleBytes *int) ([]models.RestStub, error) {
	status := 0
	for code := range op.Responses {
		n, err := strconv.Atoi(code)
		if err == nil && code == strconv.Itoa(n) && n >= 100 && n <= 599 && (status == 0 || n < status) {
			status = n
		}
	}
	media := "application/json"
	examples := []namedImportExample{{importExample: &importExample{}}}
	if status == 0 {
		status = 200
	} else {
		var err error
		media, examples, err = c.responseExamples(op.Responses[strconv.Itoa(status)], path, method, status)
		if err != nil {
			return nil, err
		}
	}
	return c.exampleStubs(project, method, path, inherited, op, status, strconv.Itoa(status), media, examples, exampleBytes)
}

func (c *importComponents) exampleStubs(project int, method, path string, inherited json.RawMessage, op importOperation, status int, statusKey, media string, examples []namedImportExample, exampleBytes *int) ([]models.RestStub, error) {
	name := op.OperationID
	if name == "" {
		name = method + " " + path
	}
	name = strings.ReplaceAll(name, " ", "_")
	headers, _ := json.Marshal(map[string]string{"Content-Type": media})
	base := models.RestStub{Name: name, ProjectId: project, Method: method, Path: path, QueryParams: "{}", ResponseHeaders: string(headers), ResponseStatus: status, Type: "json", ResponseBody: "{}", ResponseSequence: "[]"}
	var parameters map[string]map[string]*importParameter
	result := make([]models.RestStub, 0, len(examples))
	generatedRoutes := map[string]bool{}
	for _, example := range examples {
		stub := base
		if c.contractGeneration {
			stub.OpenAPISourceKey = openAPISourceKey(path, method, statusKey, media, example.name)
			if statusKey != "400" && statusKey != "422" {
				stub.OpenAPIGroupKey = openAPISourceKey(path, method, statusKey, media, "")
			}
		}
		if !(c.contractGeneration && (statusKey == "422" || statusKey == "400")) && (len(example.ParameterValues) > 0 || c.generateParameters) {
			var err error
			if parameters == nil {
				parameters, err = c.routeParameters(inherited, op.Parameters)
				if err != nil {
					return nil, err
				}
			}
			for attempt := 0; ; attempt++ {
				err = c.setExampleRoute(&stub, path, method, example.ParameterValues, parameters)
				if err != nil {
					return nil, fmt.Errorf("example %q: %w", example.name, err)
				}
				if !c.generateParameters {
					break
				}
				key := importRouteKey(stub)
				if !generatedRoutes[key] {
					generatedRoutes[key] = true
					break
				}
				if c.contractGeneration && (len(parameters) == 0 || attempt == 15) {
					break
				}
				if attempt == 15 {
					return nil, fmt.Errorf("examples of %s %s require distinct path or query values", method, path)
				}
			}
			if len(examples) > 1 {
				stub.Name += "_" + example.name
			}
			*exampleBytes += len(stub.Path) + len(stub.Name) + len(stub.QueryParams)
			if stub.RequestConditions != nil {
				conditions, err := json.Marshal(stub.RequestConditions)
				if err != nil {
					return nil, err
				}
				*exampleBytes += len(conditions)
			}
		}
		body := example.Value
		*exampleBytes += len(body)
		if *exampleBytes > 32<<20 {
			return nil, errExpandedExamples
		}
		if len(body) > 0 {
			if media == "application/json" || strings.HasSuffix(media, "+json") {
				stub.ResponseBody = string(body)
			} else {
				stub.Type = "text"
				if media == "application/octet-stream" {
					stub.Type = "base64"
				}
				if body[0] != '"' || json.Unmarshal(body, &stub.ResponseBody) != nil {
					return nil, fmt.Errorf("expected a string example for %s", media)
				}
			}
		}
		result = append(result, stub)
	}
	return result, nil
}
