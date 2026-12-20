package rest

import (
	"errors"
	"maps"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// The discriminator describes the enclosing union. The same component may
// appear with a different tag in another union, so never edit the schema or
// a map borrowed from an example.
func (b *sampleBudget) discriminatedValue(d *openapi3.Discriminator, branch *openapi3.SchemaRef, value any) (any, error) {
	const prefix = "#/components/schemas/"
	object, ok := value.(map[string]any)
	if !ok || !strings.HasPrefix(branch.Ref, prefix) {
		return nil, errors.New("discriminator requires a referenced object schema")
	}
	name := d.PropertyName
	tags := make([]string, 0, 1)
	for key, ref := range d.Mapping {
		if ref.Ref == branch.Ref {
			tags = append(tags, key)
		}
	}
	if len(tags) == 0 {
		implicit := strings.TrimPrefix(branch.Ref, prefix)
		if target, exists := d.Mapping[implicit]; exists && target.Ref != branch.Ref {
			return nil, errors.New("discriminator name maps to another schema")
		}
		tags = append(tags, implicit)
	}
	sort.Strings(tags)
	old, exists := object[name]
	for _, tag := range tags {
		if old == tag {
			return value, nil
		}
	}
	for _, tag := range tags {
		if !acceptsDiscriminator(branch.Value, name, tag) {
			continue
		}
		// Account for the tag before exposing the new map to validation.
		cost := len(tag)
		if !exists {
			cost += len(name)
		} else if previous, ok := old.(string); ok {
			cost -= len(previous)
		}
		if cost > b.bytes {
			return nil, errSampleLimit
		}
		b.bytes -= cost
		result := maps.Clone(object)
		result[name] = tag
		return result, nil
	}
	return nil, errors.New("discriminator does not match the component schema or explicit example")
}

func acceptsDiscriminator(s *openapi3.Schema, name, tag string) bool {
	if s.Example != nil || s.Default != nil || len(s.Enum) > 0 {
		return false
	}
	if prop := s.Properties[name]; prop != nil {
		def := prop.Value
		if def.WriteOnly || def.Example != nil || def.Default != nil || def.VisitJSON(tag) != nil {
			return false
		}
	}
	for _, base := range s.AllOf {
		if !acceptsDiscriminator(base.Value, name, tag) {
			return false
		}
	}
	return true
}
