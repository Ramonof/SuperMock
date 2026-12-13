package rest

import (
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// kin-openapi exposes content as a map. Preserve the source order once per
// contract revision so equal preferences use the author's first representation.
type contractMediaKey struct{ path, method, status string }
type contractMediaIndex map[contractMediaKey][]string

func mappingValue(node *yaml.Node, key string) *yaml.Node {
	if node != nil && node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	if node != nil && node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				return node.Content[i+1]
			}
		}
	}
	return nil
}

func resolveContractNode(root, node *yaml.Node) *yaml.Node {
	seen := map[*yaml.Node]bool{}
	for node != nil && !seen[node] {
		seen[node] = true
		if node.Kind == yaml.AliasNode {
			node = node.Alias
			continue
		}
		ref := mappingValue(node, "$ref")
		if ref == nil {
			return node
		}
		pointer, ok := strings.CutPrefix(ref.Value, "#/")
		if !ok {
			return nil
		}
		node = root
		for _, key := range strings.Split(pointer, "/") {
			node = mappingValue(node, strings.ReplaceAll(strings.ReplaceAll(key, "~1", "/"), "~0", "~"))
		}
	}
	return nil
}

func indexContractMedia(document string) contractMediaIndex {
	index := contractMediaIndex{}
	var source yaml.Node
	if yaml.Unmarshal([]byte(document), &source) != nil || len(source.Content) != 1 {
		return index
	}
	root := source.Content[0]
	paths := resolveContractNode(root, mappingValue(root, "paths"))
	if paths == nil || paths.Kind != yaml.MappingNode {
		return index
	}
	for i := 0; i < len(paths.Content); i += 2 {
		path := paths.Content[i].Value
		item := resolveContractNode(root, paths.Content[i+1])
		if item == nil || item.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j < len(item.Content); j += 2 {
			method := strings.ToUpper(item.Content[j].Value)
			responses := resolveContractNode(root, mappingValue(item.Content[j+1], "responses"))
			if responses == nil || responses.Kind != yaml.MappingNode {
				continue
			}
			for k := 0; k < len(responses.Content); k += 2 {
				key := contractMediaKey{path, method, responses.Content[k].Value}
				response := resolveContractNode(root, responses.Content[k+1])
				content := resolveContractNode(root, mappingValue(response, "content"))
				if content == nil || content.Kind != yaml.MappingNode {
					continue
				}
				for n := 0; n < len(content.Content); n += 2 {
					index[key] = append(index[key], content.Content[n].Value)
				}
			}
		}
	}
	return index
}

func orderedMediaNames(indexed []string, contentNames []string) []string {
	names := slices.Clone(indexed)
	slices.Sort(contentNames)
	for _, name := range contentNames {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}
