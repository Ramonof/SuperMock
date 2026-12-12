package models

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"reflect"
	"slices"
	"strings"

	"github.com/antchfx/xmlquery"
)

type xmlBodyPattern struct {
	source   string
	expected xmlValue
}

func newXMLBodyPattern(fields map[string]json.RawMessage) (*xmlBodyPattern, error) {
	var source string
	if len(fields) != 1 || json.Unmarshal(fields["equalToXml"], &source) != nil {
		return nil, errors.New("equalToXml requires an XML document")
	}
	doc, err := parseXMLDocument([]byte(source))
	if err != nil {
		return nil, err
	}
	return &xmlBodyPattern{source, normalizeXML(doc)}, nil
}

type xmlValue struct {
	kind     xmlquery.NodeType
	name     xml.Name
	text     string
	attrs    map[xml.Name]string
	children []xmlValue
}

func normalizeXML(n *xmlquery.Node) xmlValue {
	v := xmlValue{kind: n.Type, name: xml.Name{Space: n.NamespaceURI, Local: n.Data}}
	if n.ProcInst != nil {
		v.text = n.ProcInst.Inst
	}
	for _, a := range n.Attr {
		if a.NamespaceURI == xmlnsNamespace {
			continue
		}
		if v.attrs == nil {
			v.attrs = make(map[xml.Name]string)
		}
		v.attrs[xml.Name{Space: a.NamespaceURI, Local: a.Name.Local}] = a.Value
	}
	var text strings.Builder
	elementsOnly := true
	flush := func() {
		if value := strings.Trim(text.String(), " \t\r\n"); value != "" {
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
			v.children = append(v.children, normalizeXML(child))
		}
	}
	flush()
	if elementsOnly {
		slices.SortStableFunc(v.children, func(a, b xmlValue) int {
			if d := strings.Compare(a.name.Space, b.name.Space); d != 0 {
				return d
			}
			return strings.Compare(a.name.Local, b.name.Local)
		})
	}
	return v
}

func (p *xmlBodyPattern) matches(actual xmlValue) bool { return reflect.DeepEqual(p.expected, actual) }
