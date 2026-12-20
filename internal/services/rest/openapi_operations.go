package rest

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
)

type contractOperations struct {
	Revision   string              `json:"revision"`
	Operations []contractOperation `json:"operations"`
}

type contractOperation struct {
	Path        string   `json:"path"`
	Method      string   `json:"method"`
	OperationID string   `json:"operationId,omitempty"`
	Summary     string   `json:"summary,omitempty"`
	Deprecated  bool     `json:"deprecated,omitempty"`
	Responses   []string `json:"responses"`
	Line        int      `json:"line,omitempty"`
	Column      int      `json:"column,omitempty"`
}

// The saved contract has already passed validation. Use the same OpenAPI
// loader as the router, and read source positions separately so navigation
// never needs to reformat the original JSON or YAML.
func indexContractOperations(ctx context.Context, contract models.OpenAPIContract) (contractOperations, error) {
	loader := openapi3.NewLoader()
	loader.Context = ctx
	doc, err := loader.LoadFromData([]byte(contract.Document))
	if err != nil || doc.Paths == nil {
		return contractOperations{}, errors.New("missing OpenAPI paths")
	}
	result := contractOperations{Revision: strconv.FormatInt(contract.Revision, 10), Operations: []contractOperation{}}
	locations := operationLocations(contract.Document)
	paths := doc.Paths.Map()
	// Shared path items may repeat large summaries in a short document.
	remaining := 16 << 20
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		if err := ctx.Err(); err != nil {
			return contractOperations{}, err
		}
		item := paths[path]
		if item == nil {
			continue
		}
		methods := item.Operations()
		for _, method := range slices.Sorted(maps.Keys(methods)) {
			op := methods[method]
			entry := contractOperation{Path: path, Method: method, OperationID: op.OperationID, Summary: op.Summary, Deprecated: op.Deprecated, Responses: []string{}}
			if op.Responses != nil {
				for code := range op.Responses.Map() {
					if !strings.HasPrefix(strings.ToLower(code), "x-") {
						entry.Responses = append(entry.Responses, code)
						remaining -= len(code) + 4
					}
				}
				slices.Sort(entry.Responses)
			}
			remaining -= len(path) + len(entry.OperationID) + len(entry.Summary) + 128
			if remaining < 0 {
				return contractOperations{}, errors.New("OpenAPI operation index too large")
			}
			if key := locations[path][method]; key != nil {
				entry.Line, entry.Column = key.Line, key.Column
			}
			result.Operations = append(result.Operations, entry)
		}
	}
	return result, nil
}

// yaml.v3 reports one-based Unicode code point positions, including for
// quoted method keys in JSON. Resolve local path-item references to the
// declaration. Omit positions if a construct has no direct source key.
func operationLocations(document string) map[string]map[string]*yaml.Node {
	var source yaml.Node
	if yaml.Unmarshal([]byte(document), &source) != nil || len(source.Content) != 1 {
		return nil
	}
	root := source.Content[0]
	paths := resolveContractNode(root, mappingValue(root, "paths"))
	if paths == nil || paths.Kind != yaml.MappingNode {
		return nil
	}
	locations := make(map[string]map[string]*yaml.Node)
	byItem := make(map[*yaml.Node]map[string]*yaml.Node)
	for i := 0; i < len(paths.Content); i += 2 {
		path := paths.Content[i].Value
		item := resolveContractNode(root, paths.Content[i+1])
		if item == nil || item.Kind != yaml.MappingNode {
			continue
		}
		if byItem[item] == nil {
			keys := make(map[string]*yaml.Node)
			for j := 0; j < len(item.Content); j += 2 {
				key := item.Content[j]
				keys[strings.ToUpper(key.Value)] = key
			}
			byItem[item] = keys
		}
		locations[path] = byItem[item]
	}
	return locations
}
