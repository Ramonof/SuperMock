package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

type importComponents struct {
	generateDefaults   bool
	contractGeneration bool
	generateParameters bool
	document           []byte
	schemaDocument     *openapi3.T
	Responses          map[string]json.RawMessage `json:"responses"`
	Examples           map[string]json.RawMessage `json:"examples"`
	Parameters         map[string]json.RawMessage `json:"parameters"`
	resolvedResponses  map[string]*importResponse
	resolvedExamples   map[string]*importExample
	resolvedParameters map[string]*importParameter
	Headers            map[string]json.RawMessage `json:"headers"`
	resolvedHeaders    map[string]*importParameter
}

type importResponse struct {
	Prototype bool                       `json:"x-supermock-prototype"`
	Headers   map[string]json.RawMessage `json:"headers"`
	Content   map[string]importMedia     `json:"content"`
}
type importExample struct {
	Prototype       bool                       `json:"x-supermock-prototype"`
	Inline          bool                       `json:"x-supermock-inline"`
	Value           json.RawMessage            `json:"value"`
	ParameterValues map[string]json.RawMessage `json:"x-parameter-values"`
}
type namedImportExample struct {
	name string
	*importExample
}

type importMedia struct {
	Prototype bool                       `json:"x-supermock-prototype"`
	Schema    json.RawMessage            `json:"schema"`
	Example   json.RawMessage            `json:"example"`
	Examples  map[string]json.RawMessage `json:"examples"`
}

// A reference is resolved within its component collection in the uploaded document.
func readImportComponent[T any](raw json.RawMessage, collection string, components map[string]json.RawMessage, cache *map[string]*T) (*T, error) {
	seen := map[string]bool{}
	var value *T
	for {
		var link struct {
			Ref *string `json:"$ref"`
		}
		if err := json.Unmarshal(raw, &link); err != nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return nil, fmt.Errorf("expected an object in %s", collection)
		}
		if link.Ref == nil {
			if err := json.Unmarshal(raw, &value); err != nil {
				return nil, err
			}
			break
		}
		name, ok := strings.CutPrefix(*link.Ref, "#/components/"+collection+"/")
		name, err := url.PathUnescape(name)
		if !ok || err != nil || name == "" || strings.Contains(name, "/") {
			return nil, fmt.Errorf("expected a local reference to components/%s", collection)
		}
		if value = (*cache)[name]; value != nil {
			break
		}
		if seen[name] {
			return nil, fmt.Errorf("cyclic %s reference %q", collection, name)
		}
		seen[name] = true
		raw, ok = components[name]
		if !ok {
			return nil, fmt.Errorf("missing %s component %q", collection, name)
		}
	}
	for name := range seen {
		if *cache == nil {
			*cache = make(map[string]*T)
		}
		(*cache)[name] = value
	}
	return value, nil
}

func (c *importComponents) responseExamples(raw json.RawMessage, path, method string, status int) (string, []namedImportExample, error) {
	response, err := readImportComponent(raw, "responses", c.Responses, &c.resolvedResponses)
	if err != nil {
		return "", nil, err
	}
	if len(response.Content) == 0 {
		return "application/json", []namedImportExample{{importExample: &importExample{}}}, nil
	}
	mediaTypes := make([]string, 0, len(response.Content))
	for media := range response.Content {
		mediaTypes = append(mediaTypes, media)
	}
	sort.Strings(mediaTypes)
	media := mediaTypes[0]
	examples, err := c.mediaExamples(response.Content[media], path, method, strconv.Itoa(status), media)
	return media, examples, err
}

func (c *importComponents) mediaExamples(entry importMedia, path, method, statusKey, media string) ([]namedImportExample, error) {
	var err error
	if len(entry.Examples) == 0 {
		if len(entry.Example) == 0 && len(entry.Schema) > 0 {
			entry.Example, err = c.generateResponseExample(path, method, statusKey, media)
			if err != nil {
				return nil, err
			}
		}
		return []namedImportExample{{importExample: &importExample{Value: entry.Example}}}, nil
	}
	if len(entry.Example) > 0 {
		return nil, errors.New("provide either example or examples for a media type")
	}
	names := make([]string, 0, len(entry.Examples))
	for name := range entry.Examples {
		names = append(names, name)
	}
	sort.Strings(names)
	var selected []namedImportExample
	fallback := false
	for _, name := range names {
		example, err := readImportComponent(entry.Examples[name], "examples", c.Examples, &c.resolvedExamples)
		if err != nil {
			return nil, err
		}
		if c.contractGeneration {
			if example.Prototype {
				continue
			}
			if example.Inline {
				name = ""
			}
		}
		if len(example.ParameterValues) == 0 && fallback && !c.generateParameters && !c.contractGeneration {
			continue
		}
		if example.Value == nil {
			return nil, fmt.Errorf("example %q requires an inline value", name)
		}
		if len(example.ParameterValues) == 0 {
			fallback = true
		}
		selected = append(selected, namedImportExample{name, example})
	}
	if len(selected) == 0 && c.contractGeneration {
		// An existing schema can have only manual examples. Keep its original
		// generated stub when the document is saved again.
		entry.Examples = nil
		return c.mediaExamples(entry, path, method, statusKey, media)
	}
	return selected, nil
}
