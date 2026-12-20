package rest

import (
	"errors"
	"fmt"

	"github.com/getkin/kin-openapi/openapi3"
)

// Validate against the enclosing schema too: a sample valid for the selected
// branch may also match another oneOf branch, or fail a sibling constraint.
func (b *sampleBudget) alternative(s *openapi3.Schema, field string) (any, error) {
	var firstErr error
	for _, branches := range []openapi3.SchemaRefs{s.OneOf, s.AnyOf} {
		start := b.nextAlternative[s]
		for i := range branches {
			idx := (start + i) % len(branches)
			remaining := b.bytes
			value, err := b.generate(branches[idx].Value, field)
			if err == nil && s.Discriminator != nil {
				value, err = b.discriminatedValue(s.Discriminator, branches[idx], value)
			}
			if errors.Is(err, errSampleLimit) {
				return nil, err
			}
			if err == nil {
				// VisitJSON can visit every alternative for each candidate. Bound the
				// work for wide, ambiguous schemas independently of the output size.
				b.alternativeChecks += len(s.OneOf) + len(s.AnyOf)
				if b.alternativeChecks > 16*maxSampleNodes {
					return nil, errSampleLimit
				}
				if s.VisitJSON(value, openapi3.VisitAsResponse()) == nil {
					if b.nextAlternative == nil {
						b.nextAlternative = map[*openapi3.Schema]int{}
					}
					b.nextAlternative[s] = (idx + 1) % len(branches)
					return value, nil
				}
			} else if firstErr == nil {
				firstErr = err
			}
			// Failed candidates cost generation steps, but are not in the response.
			b.bytes = remaining
		}
	}
	if firstErr != nil {
		return nil, fmt.Errorf("could not generate a matching OpenAPI alternative: %w", firstErr)
	}
	return nil, errors.New("no generated example satisfies OpenAPI oneOf or anyOf; supply a media example")
}
