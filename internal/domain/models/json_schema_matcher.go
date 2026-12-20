package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

type jsonSchemaPattern struct {
	Source   json.RawMessage `json:"matchesJsonSchema"`
	Version  string          `json:"schemaVersion,omitempty"`
	compiled *jsonschema.Schema
}

// A mapping may reference definitions within the supplied schema. Never
// resolve a file or network URL supplied by a mapping or search request.
type noSchemaDownloads struct{}

func (noSchemaDownloads) Load(string) (any, error) {
	return nil, errors.New("external JSON Schema resources are disabled")
}

func newJSONSchemaPattern(fields map[string]json.RawMessage) (*jsonSchemaPattern, error) {
	p := &jsonSchemaPattern{Source: fields["matchesJsonSchema"]}
	if raw, ok := fields["schemaVersion"]; ok {
		if json.Unmarshal(raw, &p.Version) != nil || p.Version == "" {
			return nil, errors.New("expected a JSON Schema version")
		}
		delete(fields, "schemaVersion")
	}
	if len(fields) != 1 {
		return nil, errors.New("matchesJsonSchema accepts only schemaVersion")
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(noSchemaDownloads{})
	switch p.Version {
	case "", "V202012":
		compiler.DefaultDraft(jsonschema.Draft2020)
	case "V201909":
		compiler.DefaultDraft(jsonschema.Draft2019)
	case "V7":
		compiler.DefaultDraft(jsonschema.Draft7)
	case "V6":
		compiler.DefaultDraft(jsonschema.Draft6)
	case "V4":
		compiler.DefaultDraft(jsonschema.Draft4)
	default:
		return nil, errors.New("schemaVersion must be V4, V6, V7, V201909 or V202012")
	}
	raw, err := p.decodedSource()
	if err != nil {
		return nil, err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil || !utf8.Valid(raw) {
		return nil, errors.New("matchesJsonSchema requires valid JSON")
	}
	const location = "https://schema.invalid/stub.json"
	if err = compiler.AddResource(location, doc); err != nil {
		return nil, errors.New("invalid JSON Schema resource")
	}
	p.compiled, err = compiler.Compile(location)
	if err != nil {
		return nil, errors.New("invalid JSON Schema or unresolved reference")
	}
	return p, nil
}

func (p *jsonSchemaPattern) decodedSource() ([]byte, error) {
	if len(p.Source) == 0 || p.Source[0] != '"' {
		return p.Source, nil
	}
	var text string
	if err := json.Unmarshal(p.Source, &text); err != nil {
		return nil, err
	}
	return []byte(text), nil
}

// Share one precision-preserving document across schema and numeric JSONPath
// matchers, including the decoded JSON null and invalid-input cases.
func (input *bodyMatchInput) exactDocument() (any, bool) {
	if !input.exactPathParsed {
		input.exactPathParsed = true
		if !utf8.Valid(input.body) {
			input.exactPathErr = errors.New("invalid UTF-8")
		} else {
			input.exactPathValue, input.exactPathErr = jsonschema.UnmarshalJSON(bytes.NewReader(input.body))
		}
	}
	return input.exactPathValue, input.exactPathErr == nil
}
