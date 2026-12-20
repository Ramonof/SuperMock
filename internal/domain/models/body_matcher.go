package models

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/antchfx/xmlquery"
)

type BodyMatcher struct {
	operator   string
	children   []BodyMatcher
	xmlPath    *xmlPathPattern
	xmlBody    *xmlBodyPattern
	text       StringMatcher
	binary     []byte
	jsonBody   *jsonBodyPattern
	jsonPath   *jsonPathPattern
	jsonSchema *jsonSchemaPattern
}

func (m *BodyMatcher) UnmarshalJSON(data []byte) error {
	remaining := 256
	return m.decode(data, 0, &remaining)
}

func (m *BodyMatcher) decode(data []byte, depth int, remaining *int) error {
	if depth > 16 || *remaining == 0 {
		return errors.New("body matcher exceeds nesting or size limit")
	}
	*remaining--
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for _, op := range []string{"and", "or", "not"} {
		raw, ok := fields[op]
		if !ok {
			continue
		}
		if len(fields) != 1 {
			return errors.New("logical condition requires a single matcher")
		}
		parts := []json.RawMessage{raw}
		if op != "not" && (json.Unmarshal(raw, &parts) != nil || len(parts) < 2 || len(parts) > *remaining) {
			return errors.New("and/or require an array of at least two body matchers within the size limit")
		}
		children := make([]BodyMatcher, len(parts))
		for i := range parts {
			if err := children[i].decode(parts[i], depth+1, remaining); err != nil {
				return err
			}
		}
		*m = BodyMatcher{operator: op, children: children}
		return nil
	}
	if _, ok := fields["matchesXPath"]; ok {
		p, err := newXMLPathPattern(fields)
		if err != nil {
			return err
		}
		*m = BodyMatcher{xmlPath: p}
		return nil
	}
	if _, ok := fields["equalToXml"]; ok {
		p, err := newXMLBodyPattern(fields)
		if err != nil {
			return err
		}
		*m = BodyMatcher{xmlBody: p}
		return nil
	}
	if _, ok := fields["matchesJsonSchema"]; ok {
		pattern, err := newJSONSchemaPattern(fields)
		if err != nil {
			return err
		}
		*m = BodyMatcher{jsonSchema: pattern}
		return nil
	}
	if raw, ok := fields["matchesJsonPath"]; ok {
		if len(fields) != 1 {
			return errors.New("matchesJsonPath requires a single matcher")
		}
		path, err := newJSONPathPattern(raw)
		if err != nil {
			return err
		}
		*m = BodyMatcher{jsonPath: path}
		return nil
	}
	if raw, ok := fields["equalToJson"]; ok {
		delete(fields, "equalToJson")
		pattern, err := newJSONBodyPattern(raw)
		if err != nil {
			return err
		}
		for name, flag := range fields {
			if string(flag) != "true" && string(flag) != "false" {
				return fmt.Errorf("%s requires a boolean", name)
			}
			on := string(flag) == "true"
			switch name {
			case "ignoreExtraElements":
				pattern.ignoreExtra = on
			case "ignoreArrayOrder":
				pattern.ignoreOrder = on
			default:
				return fmt.Errorf("unsupported equalToJson option %q", name)
			}
		}
		*m = BodyMatcher{jsonBody: pattern}
		return nil
	}
	if raw, ok := fields["binaryEqualTo"]; ok {
		var encoded *string
		if len(fields) != 1 || json.Unmarshal(raw, &encoded) != nil || encoded == nil {
			return errors.New("binaryEqualTo requires a single base64 string")
		}
		value, err := base64.StdEncoding.DecodeString(*encoded)
		if err != nil {
			return errors.New("invalid binaryEqualTo base64")
		}
		*m = BodyMatcher{binary: value}
		return nil
	}
	var text StringMatcher
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	*m = BodyMatcher{text: text}
	return nil
}

func (m BodyMatcher) MarshalJSON() ([]byte, error) {
	if m.operator == "not" {
		return json.Marshal(map[string]BodyMatcher{"not": m.children[0]})
	}
	if m.operator != "" {
		return json.Marshal(map[string][]BodyMatcher{m.operator: m.children})
	}
	if m.xmlPath != nil {
		fields := map[string]any{"matchesXPath": m.xmlPath.source}
		if len(m.xmlPath.namespaces) > 0 {
			fields["xPathNamespaces"] = m.xmlPath.namespaces
		}
		return json.Marshal(fields)
	}
	if m.xmlBody != nil {
		return json.Marshal(m.xmlBody.options)
	}
	if m.jsonSchema != nil {
		return json.Marshal(m.jsonSchema)
	}
	if m.jsonPath != nil {
		return json.Marshal(map[string]json.RawMessage{"matchesJsonPath": m.jsonPath.source})
	}
	if m.jsonBody != nil {
		fields := map[string]any{"equalToJson": m.jsonBody.source}
		if m.jsonBody.ignoreExtra {
			fields["ignoreExtraElements"] = true
		}
		if m.jsonBody.ignoreOrder {
			fields["ignoreArrayOrder"] = true
		}
		return json.Marshal(fields)
	}
	if m.binary != nil {
		return json.Marshal(map[string]string{"binaryEqualTo": base64.StdEncoding.EncodeToString(m.binary)})
	}
	return json.Marshal(m.text)
}

type bodyMatchInput struct {
	// HTTP bodies treat zero bytes as absent. A state key can hold an empty string.
	statePresent           *bool
	body                   []byte
	jsonParsed, pathParsed bool
	jsonValue, pathValue   any
	jsonErr, pathErr       error
	xmlDocs                map[bool]*xmlquery.Node
	xmlBodies              map[xmlNormalization]xmlValue
	exactPathValue         any
	exactPathParsed        bool
	exactPathErr           error
}

func (c *RequestConditions) MatchesBody(body []byte) bool {
	return NewRequestBody(body, "").Matches(c)
}

func (input *bodyMatchInput) matchesAll(patterns []BodyMatcher) bool {
	for _, matcher := range patterns {
		if !matcher.matches(input) {
			return false
		}
	}
	return true
}

func (input *bodyMatchInput) xmlDocument(relaxed bool) *xmlquery.Node {
	if input.xmlDocs == nil {
		input.xmlDocs = make(map[bool]*xmlquery.Node)
	}
	doc, parsed := input.xmlDocs[relaxed]
	if !parsed {
		doc, _ = readXMLWithPrefixes(input.body, 0, relaxed)
		input.xmlDocs[relaxed] = doc
	}
	return doc
}

func (m *BodyMatcher) matches(input *bodyMatchInput) bool {
	switch m.operator {
	case "not":
		return !m.children[0].matches(input)
	case "and", "or":
		want := m.operator == "or"
		for _, child := range m.children {
			if child.matches(input) == want {
				return want
			}
		}
		return !want
	}
	if input.statePresent != nil && !*input.statePresent {
		return m.text.Absent != nil
	}
	switch {
	case m.xmlBody != nil || m.xmlPath != nil:
		relaxed := m.xmlBody != nil && m.xmlBody.allowUnbound()
		doc := input.xmlDocument(relaxed)
		if doc == nil {
			return false
		}
		if m.xmlPath != nil {
			return m.xmlPath.matches(doc)
		}
		mode := m.xmlBody.normalization()
		if input.xmlBodies == nil {
			input.xmlBodies = make(map[xmlNormalization]xmlValue)
		}
		value, ok := input.xmlBodies[mode]
		if !ok {
			// Keep at most two normalized trees even when many stubs use different modes.
			if len(input.xmlBodies) >= 2 {
				clear(input.xmlBodies)
			}
			value = mode.normalize(doc)
			input.xmlBodies[mode] = value
		}
		return m.xmlBody.matches(value)
	case m.jsonSchema != nil:
		doc, ok := input.exactDocument()
		return ok && m.jsonSchema.compiled.Validate(doc) == nil
	case m.jsonPath != nil:
		if !input.pathParsed {
			input.pathValue, input.pathErr = parsePathDocument(input.body)
			input.pathParsed = true
		}
		if input.pathErr != nil {
			return false
		}
		if m.jsonPath.numeric {
			doc, ok := input.exactDocument()
			return ok && m.jsonPath.matchesNumbers(input.pathValue, doc)
		}
		return m.jsonPath.matches(input.pathValue)
	case m.jsonBody != nil:
		if !input.jsonParsed {
			input.jsonValue, input.jsonErr = parseJSONBody(input.body, false)
			input.jsonParsed = true
		}
		return input.jsonErr == nil && m.jsonBody.matchesValue(m.jsonBody.expected, input.jsonValue)
	case m.binary != nil:
		return bytes.Equal(input.body, m.binary)
	default:
		if input.statePresent != nil {
			return m.text.acceptsValue(string(input.body), true, false)
		}
		return m.text.acceptsValue(string(input.body), len(input.body) != 0, true)
	}
}
