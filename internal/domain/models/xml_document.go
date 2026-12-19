package models

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/antchfx/xmlquery"
)

const xmlNamespace = "http://www.w3.org/XML/1998/namespace"
const xmlnsNamespace = "http://www.w3.org/2000/xmlns/"

type namespaceBinding struct{ prefix, previous string }

// Keep both the original prefix (for serializing a selected subtree) and
// its in-scope URI (for matching). A nested declaration shadows its parent.
func parseXMLDocument(data []byte) (*xmlquery.Node, error) {
	return readXMLDocument(data, 0)
}

// Formatting retains CDATA and bounds the tree built from a template expression.
func readXMLDocument(data []byte, formatTokenLimit int) (*xmlquery.Node, error) {
	return readXMLWithPrefixes(data, formatTokenLimit, false)
}

// Only explicit WireMock NONE and LEGACY equality patterns may use unbound
// prefixes. XPath, recording, formatting and all default comparisons stay strict.
func readXMLWithPrefixes(data []byte, formatTokenLimit int, allowUnbound bool) (*xmlquery.Node, error) {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	decoder := xml.NewDecoder(bytes.NewReader(data))
	doc := &xmlquery.Node{Type: xmlquery.DocumentNode}
	parent := doc
	bindings := map[string]string{"xml": xmlNamespace}
	var frames [][]namespaceBinding
	rootSeen := false
	first := true
	for tokens := 0; ; tokens++ {
		start := decoder.InputOffset()
		token, err := decoder.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if formatTokenLimit > 0 && tokens >= formatTokenLimit {
			return nil, errors.New("XML formatting exceeds token limit")
		}
		switch t := token.(type) {
		case xml.StartElement:
			if parent == doc {
				if rootSeen {
					return nil, errors.New("multiple XML roots")
				}
				rootSeen = true
			}
			if len(frames) >= 512 {
				return nil, errors.New("XML exceeds 512 element levels")
			}
			var frame []namespaceBinding
			for _, a := range t.Attr {
				prefix, ok := namespaceDeclaration(a.Name)
				if !ok {
					continue
				}
				if prefix == "xmlns" || a.Value == xmlnsNamespace || (prefix == "xml") != (a.Value == xmlNamespace) || (prefix != "" && a.Value == "") {
					return nil, errors.New("invalid XML namespace binding")
				}
				frame = append(frame, namespaceBinding{prefix, bindings[prefix]})
				bindings[prefix] = a.Value
			}
			frames = append(frames, frame)
			uri := bindings[t.Name.Space]
			if t.Name.Space != "" && uri == "" && !allowUnbound {
				return nil, errors.New("unbound XML element prefix")
			}
			element := &xmlquery.Node{Type: xmlquery.ElementNode, Data: t.Name.Local, Prefix: t.Name.Space, NamespaceURI: uri}
			seen := make(map[xml.Name]bool, len(t.Attr))
			for _, a := range t.Attr {
				uri := ""
				if _, declaration := namespaceDeclaration(a.Name); declaration {
					uri = xmlnsNamespace
				} else if a.Name.Space != "" {
					uri = bindings[a.Name.Space]
					if uri == "" && !allowUnbound {
						return nil, errors.New("unbound XML attribute prefix")
					}
				}
				name := xml.Name{Space: uri, Local: a.Name.Local}
				if allowUnbound {
					name = a.Name
				}
				if seen[name] {
					return nil, fmt.Errorf("duplicate XML attribute %s", name.Local)
				}
				seen[name] = true
				element.Attr = append(element.Attr, xmlquery.Attr{Name: a.Name, NamespaceURI: uri, Value: a.Value})
			}
			xmlquery.AddChild(parent, element)
			parent = element
		case xml.EndElement:
			if parent == doc || parent.Prefix != t.Name.Space || parent.Data != t.Name.Local {
				return nil, errors.New("mismatched XML closing tag")
			}
			last := len(frames) - 1
			for _, binding := range frames[last] {
				if binding.previous == "" {
					delete(bindings, binding.prefix)
				} else {
					bindings[binding.prefix] = binding.previous
				}
			}
			frames = frames[:last]
			parent = parent.Parent
		case xml.CharData:
			if parent == doc {
				if strings.Trim(string(t), " \t\r\n") != "" {
					return nil, errors.New("text outside XML root")
				}
			} else {
				kind := xmlquery.TextNode
				if formatTokenLimit > 0 && bytes.HasPrefix(data[start:], []byte("<![CDATA[")) {
					kind = xmlquery.CharDataNode
				}
				xmlquery.AddChild(parent, &xmlquery.Node{Type: kind, Data: string(t)})
			}
		case xml.Comment:
			xmlquery.AddChild(parent, &xmlquery.Node{Type: xmlquery.CommentNode, Data: string(t)})
		case xml.ProcInst:
			if strings.EqualFold(t.Target, "xml") {
				if !first || t.Target != "xml" {
					return nil, errors.New("misplaced XML declaration")
				}
			} else {
				xmlquery.AddChild(parent, &xmlquery.Node{Type: xmlquery.ProcessingInstruction, Data: t.Target, ProcInst: &xmlquery.ProcInstData{Target: t.Target, Inst: string(t.Inst)}})
			}
		case xml.Directive:
			return nil, errors.New("XML declarations other than the XML header are unsupported")
		}
		first = false
	}
	if !rootSeen || parent != doc {
		return nil, errors.New("expected a complete XML document")
	}
	return doc, nil
}

func namespaceDeclaration(name xml.Name) (string, bool) {
	if name.Space == "xmlns" {
		return name.Local, true
	}
	return "", name.Space == "" && name.Local == "xmlns"
}
