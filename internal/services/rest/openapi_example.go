package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

type importComponents struct {
	Responses         map[string]json.RawMessage `json:"responses"`
	Examples          map[string]json.RawMessage `json:"examples"`
	resolvedResponses map[string]*importResponse
	resolvedExamples  map[string]*importExample
}

type importResponse struct {
	Content map[string]importMedia `json:"content"`
}
type importExample struct {
	Value json.RawMessage `json:"value"`
}

type importMedia struct {
	Example  json.RawMessage            `json:"example"`
	Examples map[string]json.RawMessage `json:"examples"`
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

func (c *importComponents) responseExample(raw json.RawMessage) (string, json.RawMessage, error) {
	response, err := readImportComponent(raw, "responses", c.Responses, &c.resolvedResponses)
	if err != nil {
		return "", nil, err
	}
	if len(response.Content) == 0 {
		return "application/json", nil, nil
	}
	mediaTypes := make([]string, 0, len(response.Content))
	for media := range response.Content {
		mediaTypes = append(mediaTypes, media)
	}
	sort.Strings(mediaTypes)
	media := mediaTypes[0]
	entry := response.Content[media]
	if len(entry.Examples) == 0 {
		return media, entry.Example, nil
	}
	if len(entry.Example) > 0 {
		return "", nil, errors.New("provide either example or examples for a media type")
	}
	names := make([]string, 0, len(entry.Examples))
	for name := range entry.Examples {
		names = append(names, name)
	}
	sort.Strings(names)
	example, err := readImportComponent(entry.Examples[names[0]], "examples", c.Examples, &c.resolvedExamples)
	if err != nil {
		return "", nil, err
	}
	if example.Value == nil {
		return "", nil, fmt.Errorf("example %q requires an inline value", names[0])
	}
	return media, example.Value, nil
}
