package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
)

type importParameter struct {
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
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

func exampleRoute(path string, values map[string]json.RawMessage, parameters map[string]map[string]*importParameter) (string, string, error) {
	query := map[string]string{}
	var replacements []string
	expandedSize := int64(len(path))
	for key, raw := range values {
		p := parameters[key]
		if p["path"] == nil && p["query"] == nil {
			return "", "", fmt.Errorf("unknown path or query parameter %q", key)
		}
		value := string(raw)
		switch raw[0] {
		case '"':
			if err := json.Unmarshal(raw, &value); err != nil {
				return "", "", err
			}
		case 'n', '[', '{':
			return "", "", fmt.Errorf("parameter %q requires a scalar string, number or boolean", key)
		}
		if p["path"] != nil {
			token := "{" + key + "}"
			if !strings.Contains(path, token) || value == "" || strings.ContainsAny(value, "/{}") || value == "." || value == ".." {
				return "", "", fmt.Errorf("invalid path substitution for %q", key)
			}
			expandedSize += int64(strings.Count(path, token)) * int64(len(value)-len(token))
			replacements = append(replacements, token, value)
		}
		if q := p["query"]; q != nil && q.Required {
			query[key] = value
		}
	}
	if len(replacements) > 0 {
		if expandedSize > 64<<10 {
			return "", "", errors.New("expanded example path exceeds 64 KiB")
		}
		path = strings.NewReplacer(replacements...).Replace(path)
	}
	encoded, _ := json.Marshal(query)
	return path, string(encoded), nil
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
	name := op.OperationID
	if name == "" {
		name = method + " " + path
	}
	name = strings.ReplaceAll(name, " ", "_")
	headers, _ := json.Marshal(map[string]string{"Content-Type": media})
	base := models.RestStub{Name: name, ProjectId: project, Method: method, Path: path, QueryParams: "{}", ResponseHeaders: string(headers), ResponseStatus: status, Type: "json", ResponseBody: "{}", ResponseSequence: "[]"}
	var parameters map[string]map[string]*importParameter
	result := make([]models.RestStub, 0, len(examples))
	for _, example := range examples {
		stub := base
		if len(example.ParameterValues) > 0 {
			var err error
			if parameters == nil {
				parameters, err = c.routeParameters(inherited, op.Parameters)
				if err != nil {
					return nil, err
				}
			}
			stub.Path, stub.QueryParams, err = exampleRoute(path, example.ParameterValues, parameters)
			if err != nil {
				return nil, fmt.Errorf("example %q: %w", example.name, err)
			}
			if len(examples) > 1 {
				stub.Name += "_" + example.name
			}
			*exampleBytes += len(stub.Path) + len(stub.Name) + len(stub.QueryParams)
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
