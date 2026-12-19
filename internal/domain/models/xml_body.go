package models

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/antchfx/xmlquery"
)

type xmlBodyPattern struct {
	options  xmlBodyOptions
	expected xmlValue
	markers  map[string]xmlMarker
	exempt   map[string]bool
}

type xmlBodyOptions struct {
	Source      string   `json:"equalToXml"`
	Namespaces  string   `json:"namespaceAwareness,omitempty"`
	Enable      bool     `json:"enablePlaceholders,omitempty"`
	Opening     string   `json:"placeholderOpeningDelimiterRegex,omitempty"`
	Closing     string   `json:"placeholderClosingDelimiterRegex,omitempty"`
	IgnoreOrder bool     `json:"ignoreOrderOfSameNode,omitempty"`
	Exemptions  []string `json:"exemptedComparisons,omitempty"`
}

func newXMLBodyPattern(fields map[string]json.RawMessage) (*xmlBodyPattern, error) {
	var p xmlBodyPattern
	data, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&p.options); err != nil {
		return nil, err
	}
	for _, raw := range fields {
		if string(raw) == "null" {
			return nil, errors.New("XML matcher options must not be null")
		}
	}
	for _, comparison := range p.options.Exemptions {
		switch comparison {
		case "ELEMENT_TAG_NAME", "NAMESPACE_URI", "NAMESPACE_PREFIX", "NODE_TYPE", "CHILD_NODELIST_LENGTH", "CHILD_LOOKUP",
			"ELEMENT_NUM_ATTRIBUTES", "ATTR_NAME_LOOKUP", "SCHEMA_LOCATION", "NO_NAMESPACE_SCHEMA_LOCATION", "ATTR_VALUE", "TEXT_VALUE", "PROCESSING_INSTRUCTION_TARGET", "PROCESSING_INSTRUCTION_DATA":
			if p.exempt == nil {
				p.exempt = make(map[string]bool)
			}
			p.exempt[comparison] = true
		default:
			return nil, fmt.Errorf("unsupported XML comparison exemption %q", comparison)
		}
	}
	switch p.options.Namespaces {
	case "", "STRICT", "NONE", "LEGACY":
	default:
		return nil, errors.New("namespaceAwareness must be STRICT, NONE or LEGACY")
	}
	doc, err := readXMLWithPrefixes([]byte(p.options.Source), 0, p.allowUnbound())
	if err != nil {
		return nil, err
	}
	p.expected = p.normalization().normalize(doc)
	if p.options.Enable {
		if err := p.compileMarkers(); err != nil {
			return nil, err
		}
	}
	return &p, nil
}

type xmlValue struct {
	kind     xmlquery.NodeType
	name     xml.Name
	text     string
	attrs    map[xml.Name]string
	children []xmlValue
	// Used only while ordering siblings. Cleared before the normalized tree is compared.
	orderText string
}

// Remove exempt element fields before sorting siblings. Prefix spelling is
// already ignored because the parser resolves names to namespace URIs.
type xmlNormalization struct {
	namespaces                                      string
	orderByText, ignoreNamespace, ignoreElementName bool
}

func (p *xmlBodyPattern) allowUnbound() bool {
	return p.options.Namespaces == "NONE" || p.options.Namespaces == "LEGACY"
}

func (p *xmlBodyPattern) normalization() xmlNormalization {
	mode := xmlNormalization{
		orderByText:       p.options.IgnoreOrder,
		ignoreNamespace:   p.exempt["NAMESPACE_URI"],
		ignoreElementName: p.exempt["ELEMENT_TAG_NAME"],
	}
	if p.allowUnbound() {
		mode.namespaces = p.options.Namespaces
	}
	return mode
}

func (mode xmlNormalization) normalize(n *xmlquery.Node) xmlValue {
	var content *strings.Builder
	if mode.orderByText {
		content = new(strings.Builder)
	}
	v := mode.normalizeNode(n, content)
	v.orderText = ""
	return v
}

func (mode xmlNormalization) normalizeNode(n *xmlquery.Node, content *strings.Builder) xmlValue {
	start := 0
	if content != nil {
		start = content.Len()
	}
	v := xmlValue{kind: n.Type, name: xml.Name{Space: n.NamespaceURI, Local: n.Data}}
	if n.Type == xmlquery.ElementNode {
		switch mode.namespaces {
		case "NONE":
			v.name.Space = ""
			if n.Prefix != "" {
				v.name.Local = n.Prefix + ":" + n.Data
			}
		case "LEGACY":
			if n.Prefix != "" {
				v.name.Space = ""
			}
		}
		if mode.ignoreNamespace {
			v.name.Space = ""
		}
		if mode.ignoreElementName {
			v.name.Local = ""
		}
	}
	if n.ProcInst != nil {
		v.text = n.ProcInst.Inst
	}
	for _, a := range n.Attr {
		if a.NamespaceURI == xmlnsNamespace && mode.namespaces != "NONE" {
			continue
		}
		if v.attrs == nil {
			v.attrs = make(map[xml.Name]string)
		}
		key := xml.Name{Space: a.NamespaceURI, Local: a.Name.Local}
		if mode.namespaces != "" {
			key = a.Name
		}
		v.attrs[key] = a.Value
	}
	var text strings.Builder
	elementsOnly := true
	flush := func() {
		if value := strings.Trim(text.String(), " \t\r\n"); value != "" {
			if content != nil {
				content.WriteString(value)
			}
			v.children = append(v.children, xmlValue{kind: xmlquery.TextNode, text: value})
			elementsOnly = false
		}
		text.Reset()
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		switch child.Type {
		case xmlquery.CommentNode:
			continue
		case xmlquery.TextNode:
			text.WriteString(child.Data)
		default:
			flush()
			if child.Type != xmlquery.ElementNode {
				elementsOnly = false
			}
			v.children = append(v.children, mode.normalizeNode(child, content))
		}
	}
	flush()
	if elementsOnly {
		slices.SortStableFunc(v.children, func(a, b xmlValue) int {
			if d := strings.Compare(a.name.Space, b.name.Space); d != 0 {
				return d
			}
			if d := strings.Compare(a.name.Local, b.name.Local); d != 0 {
				return d
			}
			return strings.Compare(a.orderText, b.orderText)
		})
	}
	if content != nil {
		v.orderText = content.String()[start:]
		for i := range v.children {
			v.children[i].orderText = ""
		}
	}
	return v
}

// XMLUnit treats schema hints separately from ordinary attribute values.
func schemaLocationComparison(name xml.Name) string {
	if name.Space == "http://www.w3.org/2001/XMLSchema-instance" {
		switch name.Local {
		case "schemaLocation":
			return "SCHEMA_LOCATION"
		case "noNamespaceSchemaLocation":
			return "NO_NAMESPACE_SCHEMA_LOCATION"
		}
	}
	return ""
}

func (p *xmlBodyPattern) matches(actual xmlValue) bool {
	return p.compare(p.expected, actual)
}
