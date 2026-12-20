package rest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/rand/v2"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"SuperStub/internal/openapimatch"
	"SuperStub/internal/samplepattern"

	"github.com/getkin/kin-openapi/openapi3"
)

func (c *importComponents) schemaPath(path string) (*openapi3.PathItem, error) {
	if c.schemaDocument == nil {
		loader := openapi3.NewLoader()
		doc, err := loader.LoadFromData(c.document)
		if err != nil {
			return nil, fmt.Errorf("resolve OpenAPI schemas: %w", err)
		}
		if !openapimatch.SupportedVersion(doc.OpenAPI) || doc.Paths == nil {
			return nil, errors.New("schema generation requires OpenAPI 3.0 or 3.1 with paths or an explicit media example")
		}
		c.schemaDocument = doc
	}
	item := c.schemaDocument.Paths.Value(path)
	if item == nil {
		return nil, errors.New("path missing from schema document")
	}
	return item, nil
}

func (c *importComponents) generateResponseExample(path, method, statusKey, media string) (json.RawMessage, error) {
	item, err := c.schemaPath(path)
	if err != nil {
		return nil, err
	}
	if item.GetOperation(method) == nil {
		return nil, errors.New("response operation missing from schema document")
	}
	response := item.GetOperation(method).Responses.Value(statusKey)
	if response == nil || response.Value == nil {
		return nil, errors.New("response definition could not be resolved")
	}
	content := response.Value.Content[media]
	if content == nil || content.Schema == nil || content.Schema.Value == nil {
		return nil, errors.New("response schema could not be resolved")
	}
	return generateSchemaExample(content.Schema.Value, "", c.schemaDocument.IsOpenAPI31OrLater())
}

const maxGeneratedBytes = 1 << 20
const maxSampleNodes = 4096

var errSampleLimit = errors.New("response schema exceeds the sample generation limit")

// Bound the expanded reference graph before handing it to the schema validator.
func checkSampleSchema(s *openapi3.Schema, stack map[*openapi3.Schema]bool, remaining *int) error {
	if s == nil {
		return errors.New("unresolved response schema")
	}
	if stack[s] {
		return errors.New("recursive response schema requires an explicit example")
	}
	*remaining--
	if *remaining < 0 || len(stack) >= 64 {
		return errSampleLimit
	}
	stack[s] = true
	defer delete(stack, s)
	children := []*openapi3.SchemaRef{s.Not, s.Items, s.AdditionalProperties.Schema, s.Contains, s.PropertyNames, s.ContentSchema, s.If, s.Then, s.Else, s.UnevaluatedItems.Schema, s.UnevaluatedProperties.Schema}
	children = append(children, s.PrefixItems...)
	children = append(children, s.OneOf...)
	children = append(children, s.AnyOf...)
	children = append(children, s.AllOf...)
	for _, fields := range []openapi3.Schemas{s.Properties, s.PatternProperties, s.DependentSchemas, s.Defs} {
		for _, v := range fields {
			children = append(children, v)
		}
	}
	for _, ref := range children {
		if ref != nil {
			if err := checkSampleSchema(ref.Value, stack, remaining); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateSampleSchema(s *openapi3.Schema, dialect31 bool) error {
	if dialect31 {
		return s.Validate(context.Background(), openapi3.IsOpenAPI31OrLater())
	}
	return s.Validate(context.Background())
}

func sampleOptions(dialect31 bool) []openapi3.SchemaValidationOption {
	if dialect31 {
		return []openapi3.SchemaValidationOption{openapi3.EnableJSONSchema2020()}
	}
	return nil
}

func generateSchemaExample(s *openapi3.Schema, field string, dialect31 bool) (json.RawMessage, error) {
	return sampleBudget{dialect31: dialect31}.example(s, field)
}

func (budget sampleBudget) example(s *openapi3.Schema, field string) (json.RawMessage, error) {
	nodes := maxSampleNodes
	if err := checkSampleSchema(s, map[*openapi3.Schema]bool{}, &nodes); err != nil {
		return nil, err
	}
	if err := validateSampleSchema(s, budget.dialect31); err != nil {
		return nil, fmt.Errorf("invalid response schema: %w", err)
	}
	budget.nodes, budget.bytes = maxSampleNodes, maxGeneratedBytes
	value, err := budget.generate(s, field)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if len(data) > maxGeneratedBytes {
		return nil, errSampleLimit
	}
	if err := budget.validateResponse(s, value); err != nil {
		return nil, errors.New("could not generate a value satisfying the response schema; supply a media example")
	}
	return data, nil
}

func (b *sampleBudget) validateResponse(s *openapi3.Schema, value any) error {
	return s.VisitJSON(value, append(sampleOptions(b.dialect31), openapi3.VisitAsResponse())...)
}

type sampleBudget struct {
	requestParameter  bool
	dialect31         bool
	nodes, bytes      int
	patterns          map[*openapi3.Schema]func() string
	alternativeChecks int
	nextAlternative   map[*openapi3.Schema]int
}

func (b *sampleBudget) generate(s *openapi3.Schema, field string) (any, error) {
	b.nodes--
	if b.nodes < 0 || b.bytes < 0 {
		return nil, errSampleLimit
	}
	var literal any
	supplied := true
	switch {
	case b.dialect31 && s.Const != nil:
		literal = s.Const
	case b.dialect31 && len(s.Examples) > 0:
		literal = s.Examples[0]
	case s.Example != nil:
		literal = s.Example
	case s.Default != nil:
		literal = s.Default
	case len(s.Enum) > 0:
		literal = s.Enum[rand.IntN(len(s.Enum))]
	default:
		supplied = false
	}
	if supplied {
		if !preciseSampleLiteral(literal) {
			return nil, errors.New("provide a media example to preserve integers outside the exact floating-point range")
		}
		raw, err := json.Marshal(literal)
		if err != nil {
			return nil, err
		}
		b.bytes -= len(raw)
		if b.bytes < 0 {
			return nil, errSampleLimit
		}
		return literal, nil
	}
	if extension, ok := s.Extensions["x-faker"]; ok {
		value, err := b.fakerSample(s, extension)
		b.bytes -= len(value)
		if b.bytes < 0 {
			return nil, errSampleLimit
		}
		return value, err
	}
	if len(s.OneOf) > 0 || len(s.AnyOf) > 0 {
		return b.alternative(s, field)
	}
	// Prefer a concrete example over null for nullable unions.
	if b.dialect31 && s.Type.IsMultiple() {
		for _, typ := range s.Type.Slice() {
			if typ != "null" {
				selected := *s
				selected.Type = &openapi3.Types{typ}
				s = &selected
				break
			}
		}
	}
	switch {
	case s.Type.Is("null"):
		return nil, nil
	case s.Type.Is("object") || len(s.Properties) > 0 || len(s.AllOf) > 0:
		obj := map[string]any{}
		for _, branch := range s.AllOf {
			v, err := b.generate(branch.Value, field)
			if err != nil {
				return nil, err
			}
			fields, ok := v.(map[string]any)
			if !ok {
				return nil, errors.New("non-object allOf requires a response example")
			}
			for k, v := range fields {
				obj[k] = v
			}
		}
		names := make([]string, 0, len(s.Properties))
		for name := range s.Properties {
			names = append(names, name)
		}
		sort.Strings(names)
		// Required properties must fit before optional properties when maxProperties is set.
		for _, required := range []bool{true, false} {
			for _, name := range names {
				prop := s.Properties[name].Value
				if prop.WriteOnly || slices.Contains(s.Required, name) != required || (!required && prop.Always != nil && !*prop.Always) {
					continue
				}
				if !required && s.MaxProps != nil && uint64(len(obj)) >= *s.MaxProps {
					break
				}
				b.bytes -= len(name)
				v, err := b.generate(prop, name)
				if err != nil {
					return nil, err
				}
				obj[name] = v
			}
		}
		return obj, nil
	case s.Type.Is("array") || s.Items != nil || len(s.PrefixItems) > 0:
		n := max(uint64(len(s.PrefixItems)), s.MinItems)
		if s.Items != nil && len(s.PrefixItems) == 0 {
			n = max(n, 1)
		}
		if s.MaxItems != nil {
			n = min(n, *s.MaxItems)
		}
		if n > uint64(b.nodes) {
			return nil, errSampleLimit
		}
		items := make([]any, 0, n)
		seen := map[string]bool{}
		for uint64(len(items)) < n {
			item := s.Items
			if len(items) < len(s.PrefixItems) {
				item = s.PrefixItems[len(items)]
			}
			schema := &openapi3.Schema{}
			if item != nil {
				schema = item.Value
				// A false prefix schema closes the tuple at this position.
				// The final validation still enforces minItems.
				if schema.Always != nil && !*schema.Always {
					break
				}
			}
			v, err := b.generate(schema, "")
			if err != nil {
				return nil, err
			}
			if s.UniqueItems {
				key, err := json.Marshal(v)
				if err != nil {
					return nil, err
				}
				if seen[string(key)] {
					continue
				}
				seen[string(key)] = true
			}
			items = append(items, v)
		}
		return items, nil
	case s.Type.Is("integer") || s.Type.Is("number"):
		return sampleNumber(s)
	case s.Type.Is("boolean"):
		return rand.IntN(2) == 1, nil
	case s.Type.Is("string"):
		if candidate, ok := inferOpenAPIString(s, field); ok {
			b.bytes -= len(candidate)
			if b.bytes < 0 {
				return nil, errSampleLimit
			}
			return candidate, nil
		}
		if s.MinLength > uint64(b.bytes) {
			return nil, errSampleLimit
		}
		if b.requestParameter && s.Format == "" && s.Pattern == "" {
			return b.parameterString(s)
		}
		value := sampleString(s.Format)
		if uint64(len(value)) < s.MinLength {
			value += strings.Repeat("x", int(s.MinLength)-len(value))
		}
		if s.MaxLength != nil && uint64(len(value)) > *s.MaxLength {
			value = value[:*s.MaxLength]
		}
		if s.Pattern != "" && s.VisitJSON(value) != nil {
			gen := b.patterns[s]
			if gen == nil {
				var err error
				gen, err = samplepattern.Compile(s.Pattern, s.MinLength, s.MaxLength)
				if err != nil {
					return nil, fmt.Errorf("cannot generate OpenAPI pattern example: %w", err)
				}
				if b.patterns == nil {
					b.patterns = map[*openapi3.Schema]func() string{}
				}
				b.patterns[s] = gen
			}
			value = gen()
		}
		b.bytes -= len(value)
		if b.bytes < 0 {
			return nil, errSampleLimit
		}
		return value, nil
	case s.Nullable:
		return nil, nil
	default:
		return map[string]any{}, nil
	}
}

func preciseSampleLiteral(value any) bool {
	switch v := value.(type) {
	case float64:
		return math.Abs(v) < 1<<53
	case []any:
		for _, item := range v {
			if !preciseSampleLiteral(item) {
				return false
			}
		}
	case map[string]any:
		for _, item := range v {
			if !preciseSampleLiteral(item) {
				return false
			}
		}
	}
	return true
}

func sampleNumber(s *openapi3.Schema) (float64, error) {
	step := 1.0
	if s.MultipleOf != nil {
		step = *s.MultipleOf
		if step <= 0 || step < 1e-10 {
			return 0, errors.New("supply a response example for this multipleOf")
		}
		if s.Type.Is("integer") {
			// For a reduced fraction p/q, every integer multiple is a multiple of p.
			f, _ := new(big.Rat).SetString(strconv.FormatFloat(step, 'g', -1, 64))
			step, _ = new(big.Float).SetInt(f.Num()).Float64()
		}
	}
	window := math.Max(100, 32*step)
	lo, hi := 0.0, window
	lower, upper := s.Min, s.Max
	strictLower, strictUpper := s.ExclusiveMin.IsTrue(), s.ExclusiveMax.IsTrue()
	if bound := s.ExclusiveMin.Value; bound != nil && (lower == nil || *bound >= *lower) {
		lower, strictLower = bound, true
	}
	if bound := s.ExclusiveMax.Value; bound != nil && (upper == nil || *bound <= *upper) {
		upper, strictUpper = bound, true
	}
	if lower != nil {
		lo = *lower
		hi = math.Max(hi, lo+window)
	}
	if upper != nil {
		hi = *upper
		if lower == nil {
			lo = math.Min(0, hi-window)
		}
	}
	if strictLower {
		lo = math.Nextafter(lo, math.Inf(1))
	}
	if strictUpper {
		hi = math.Nextafter(hi, math.Inf(-1))
	}
	if s.Type.Is("integer") {
		lo = math.Max(lo, -(1<<53)+1)
		hi = math.Min(hi, (1<<53)-1)
	}
	if hi < lo || step <= 0 {
		return 0, errors.New("response schema has no usable numeric interval")
	}
	if !s.Type.Is("integer") && s.MultipleOf == nil {
		return lo + (hi-lo)*rand.Float64(), nil
	}
	// Recover the decimal inputs before dividing: in binary floating point
	// floor(0.3/0.1) is 2, so a valid singleton interval would disappear.
	if math.IsInf(lo, 0) || math.IsInf(hi, 0) || math.IsInf(step, 0) {
		return 0, errors.New("non-finite sample interval")
	}
	decimal := func(v float64) *big.Rat {
		r, _ := new(big.Rat).SetString(strconv.FormatFloat(v, 'g', -1, 64))
		return r
	}
	grid := decimal(step)
	index := func(bound float64, ceil bool) *big.Int {
		quotient := new(big.Rat).Quo(decimal(bound), grid)
		n, rem := new(big.Int).DivMod(quotient.Num(), quotient.Denom(), new(big.Int))
		if ceil && rem.Sign() != 0 {
			n.Add(n, big.NewInt(1))
		}
		return n
	}
	first, last := index(lo, true), index(hi, false)
	if first.Cmp(last) > 0 {
		return 0, errors.New("response schema has no multiple in the numeric interval")
	}
	width := new(big.Int).Sub(last, first)
	choices := 100
	if width.Cmp(big.NewInt(99)) < 0 {
		choices = int(width.Int64()) + 1
	}
	first.Add(first, big.NewInt(int64(rand.IntN(choices))))
	sample, _ := new(big.Rat).Mul(new(big.Rat).SetInt(first), grid).Float64()
	return sample, nil
}

// Vary the whole string: truncating a fixed prefix makes short parameter
// matchers identical across examples. A large maxLength need not allocate
// a large string, while an explicit minLength above 200 must still be met.
func (b *sampleBudget) parameterString(s *openapi3.Schema) (string, error) {
	upper := min(max(uint64(200), s.MinLength), uint64(b.bytes))
	if s.MaxLength != nil {
		upper = min(upper, *s.MaxLength)
	}
	if upper < s.MinLength {
		return "", errSampleLimit
	}
	lower := s.MinLength
	if lower == 0 {
		lower = min(3, upper)
	}
	size := int(lower) + rand.IntN(int(upper-lower)+1)
	b.bytes -= size
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	buf := make([]byte, size)
	for i := range buf {
		buf[i] = alphabet[rand.IntN(len(alphabet))]
	}
	return string(buf), nil
}

func sampleString(format string) string {
	n := rand.Uint32()
	switch format {
	case "uuid":
		return fmt.Sprintf("%08x-%04x-4%03x-8%03x-%012x", n, rand.Uint32()&0xffff, rand.Uint32()&0xfff, rand.Uint32()&0xfff, rand.Uint64()&0xffffffffffff)
	case "date", "date-time":
		t := time.Unix(946684800+rand.Int64N(30*365*86400), 0).UTC()
		if format == "date" {
			return t.Format(time.DateOnly)
		}
		return t.Format(time.RFC3339)
	case "email":
		return fmt.Sprintf("user-%x@example.test", n)
	case "hostname":
		return fmt.Sprintf("host-%x.example.test", n)
	case "uri", "url":
		return fmt.Sprintf("https://example.test/items/%x", n)
	case "ipv4":
		return fmt.Sprintf("192.0.2.%d", 1+rand.IntN(254))
	case "ipv6":
		return fmt.Sprintf("2001:db8::%x", n&0xffff)
	case "byte":
		return base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("sample-%x", n)))
	default:
		return fmt.Sprintf("sample-%x", n)
	}
}
