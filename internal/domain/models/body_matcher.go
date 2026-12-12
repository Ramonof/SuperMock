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
	xmlPath  *xmlPathPattern
	xmlBody  *xmlBodyPattern
	text     StringMatcher
	binary   []byte
	jsonBody *jsonBodyPattern
	jsonPath *jsonPathPattern
}

func (m *BodyMatcher) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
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
	if m.xmlPath != nil {
		fields := map[string]any{"matchesXPath": m.xmlPath.source}
		if len(m.xmlPath.namespaces) > 0 {
			fields["xPathNamespaces"] = m.xmlPath.namespaces
		}
		return json.Marshal(fields)
	}
	if m.xmlBody != nil {
		return json.Marshal(map[string]string{"equalToXml": m.xmlBody.source})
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

func (c *RequestConditions) MatchesBody(body []byte) bool {
	var actual any
	var parsed bool
	var pathDocument any
	var pathParsed bool
	var xmlBody *xmlValue
	var xmlDoc *xmlquery.Node
	for _, matcher := range c.BodyPatterns {
		if (matcher.xmlBody != nil || matcher.xmlPath != nil) && xmlDoc == nil {
			var err error
			xmlDoc, err = parseXMLDocument(body)
			if err != nil {
				return false
			}
		}
		switch {
		case matcher.xmlPath != nil:
			if !matcher.xmlPath.matches(xmlDoc) {
				return false
			}
		case matcher.xmlBody != nil:
			if xmlBody == nil {
				value := normalizeXML(xmlDoc)
				xmlBody = &value
			}
			if !matcher.xmlBody.matches(*xmlBody) {
				return false
			}
		case matcher.jsonPath != nil:
			if !pathParsed {
				var err error
				pathDocument, err = parsePathDocument(body)
				if err != nil {
					return false
				}
				pathParsed = true
			}
			if !matcher.jsonPath.matches(pathDocument) {
				return false
			}
		case matcher.jsonBody != nil:
			if !parsed {
				var err error
				actual, err = parseJSONBody(body, false)
				if err != nil {
					return false
				}
				parsed = true
			}
			if !matcher.jsonBody.matchesValue(matcher.jsonBody.expected, actual) {
				return false
			}
		case matcher.binary != nil:
			if !bytes.Equal(body, matcher.binary) {
				return false
			}
		case matcher.text.Absent != nil:
			if len(body) != 0 {
				return false
			}
		default:
			if !matcher.text.accepts([]string{string(body)}) {
				return false
			}
		}
	}
	return true
}
