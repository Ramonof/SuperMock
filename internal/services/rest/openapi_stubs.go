package rest

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/oasdiff/yaml"
)

func writeOpenAPIGenerationError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, errExpandedExamples) {
		status = http.StatusRequestEntityTooLarge
	}
	http.Error(w, err.Error(), status)
}

func openAPIStubs(specBytes []byte, projectID int, generate bool) ([]models.RestStub, error) {
	return compileOpenAPIStubs(specBytes, projectID, generate, false)
}

func openAPISourceKey(path, method string, status, media, example string) *string {
	parts, _ := json.Marshal([]string{path, method, status, media, example})
	key := fmt.Sprintf("%x", sha256.Sum256(parts))
	return &key
}

func compileOpenAPIStubs(specBytes []byte, projectID int, generate, contractGeneration bool) ([]models.RestStub, error) {
	return compileOpenAPIWithDefaults(specBytes, projectID, generate, contractGeneration, false)
}

func compileOpenAPIWithDefaults(specBytes []byte, projectID int, generate, contractGeneration, defaults bool) ([]models.RestStub, error) {
	var err error
	if !json.Valid(specBytes) {
		specBytes, err = yaml.YAMLToJSON(specBytes)
		if err != nil {
			return nil, errors.New("invalid OpenAPI YAML")
		}
	}
	var doc struct {
		Components importComponents                      `json:"components"`
		OpenAPI    string                                `json:"openapi"`
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(specBytes, &doc); err != nil {
		return nil, errors.New("invalid OpenAPI JSON")
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.") || doc.Paths == nil {
		return nil, errors.New("an OpenAPI 3 document with paths is required")
	}
	doc.Components.generateDefaults = defaults
	doc.Components.contractGeneration = contractGeneration
	doc.Components.generateParameters = generate
	doc.Components.document = specBytes
	paths := make([]string, 0, len(doc.Paths))
	for path := range doc.Paths {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	stubs := make([]models.RestStub, 0)
	exampleBytes := 0
	seenNames, seenRoutes := map[string]bool{}, map[string]bool{}
	for _, path := range paths {
		operations := doc.Paths[path]
		if path == "x-supermock-any-url" {
			path = anyURL
		} else if path == anyURL {
			return nil, errors.New("use x-supermock-any-url for an any-URL route")
		}
		methods := make([]string, 0, len(operations))
		for method := range operations {
			methods = append(methods, method)
		}
		sort.Strings(methods)
		for _, method := range methods {
			rawOperation := operations[method]
			method = strings.ToUpper(method)
			switch method {
			case "X-SUPERMOCK-ANY":
				method = "ANY"
			case "X-SUPERMOCK-QUERY":
				method = "QUERY"
			case "QUERY":
				// Standard QUERY operations first appeared in OpenAPI 3.2.
				if !strings.HasPrefix(doc.OpenAPI, "3.2.") {
					continue
				}
			default:
				if !mockRequestMethod(method) {
					continue
				}
			}
			var operation importOperation
			if err := json.Unmarshal(rawOperation, &operation); err != nil {
				return nil, errors.New("invalid operation in OpenAPI document")
			}
			var candidates []models.RestStub
			if operation.Variants != nil || method == "ANY" {
				if len(operation.Variants) == 0 {
					return nil, errors.New("expected nonempty x-supermock-variants")
				}
				for _, v := range operation.Variants {
					stub := v.stub(projectID, path, method)
					if contractGeneration {
						stub.OpenAPISourceKey = openAPISourceKey(path, method, strconv.Itoa(stub.ResponseStatus), "x-supermock-variants", v.Name)
					}
					candidates = append(candidates, stub)
				}
			} else {
				build := doc.Components.operationStubs
				if contractGeneration {
					build = doc.Components.contractOperationStubs
				}
				candidates, err = build(projectID, method, path, operations["parameters"], operation, &exampleBytes)
				if err != nil {
					return nil, fmt.Errorf("%s %s: %w", method, path, err)
				}
			}
			for _, stub := range candidates {
				if err := validateRestStub(stub); err != nil {
					return nil, fmt.Errorf("invalid operation: %w", err)
				}
				route := importRouteKey(stub)
				if seenNames[stub.Name] || seenRoutes[route] {
					return nil, errors.New("OpenAPI document contains duplicate names or routes")
				}
				seenNames[stub.Name], seenRoutes[route] = true, true
				stubs = append(stubs, stub)
			}
		}
	}
	return stubs, nil
}
