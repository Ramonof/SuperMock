package models

import (
	"errors"
	"fmt"
	"math"

	"github.com/antchfx/xmlquery"
	"github.com/antchfx/xpath"
)

// XMLTemplateDocument shares a parsed request body across header and body expressions.
type XMLTemplateDocument struct {
	parsed        bool
	doc, soap     *xmlquery.Node
	soapOriginals map[*xmlquery.Node]*xmlquery.Node
}

func soapBody(doc *xmlquery.Node) *xmlquery.Node {
	for envelope := doc.FirstChild; envelope != nil; envelope = envelope.NextSibling {
		if envelope.Type != xmlquery.ElementNode || envelope.Data != "Envelope" {
			continue
		}
		switch envelope.NamespaceURI {
		case "http://schemas.xmlsoap.org/soap/envelope/", "http://www.w3.org/2003/05/soap-envelope":
		default:
			continue
		}
		for child := envelope.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == xmlquery.ElementNode && child.Data == "Body" && child.NamespaceURI == envelope.NamespaceURI {
				return child
			}
		}
	}
	return nil
}

// The XPath root is a document containing only the SOAP payload. Match payload
// elements by local name but serialize subtrees from the original namespaced XML.
func (d *XMLTemplateDocument) soapDocument() *xmlquery.Node {
	if d.soapOriginals == nil {
		d.soapOriginals = make(map[*xmlquery.Node]*xmlquery.Node)
		if body := soapBody(d.doc); body != nil {
			d.soap = &xmlquery.Node{Type: xmlquery.DocumentNode}
			d.copyPayload(d.soap, body)
		}
	}
	return d.soap
}

func (d *XMLTemplateDocument) copyPayload(parent, original *xmlquery.Node) {
	for n := original.FirstChild; n != nil; n = n.NextSibling {
		child := &xmlquery.Node{Type: n.Type, Data: n.Data, NamespaceURI: n.NamespaceURI, Attr: n.Attr, ProcInst: n.ProcInst}
		xmlquery.AddChild(parent, child)
		if n.Type == xmlquery.ElementNode {
			d.soapOriginals[child] = n
			d.copyPayload(child, n)
		}
	}
}

func (d *XMLTemplateDocument) root(body string, soap bool) *xmlquery.Node {
	if !d.parsed {
		d.parsed = true
		d.doc, _ = parseXMLDocument([]byte(body))
	}
	root := d.doc
	if root != nil && soap {
		root = d.soapDocument()
	}
	return root
}

// XMLTemplateNode retains the original qualified names when selecting from a SOAP view.
type XMLTemplateNode struct {
	node        *xmlquery.Node
	name, value string
}

func (d *XMLTemplateDocument) current(cursor *xmlquery.NodeNavigator) XMLTemplateNode {
	n := cursor.Current()
	if cursor.NodeType() == xpath.ElementNode {
		if original := d.soapOriginals[n]; original != nil {
			n = original
		}
		return XMLTemplateNode{node: n, name: qualifiedXMLName(n.Prefix, n.Data)}
	}
	name := qualifiedXMLName(cursor.Prefix(), cursor.LocalName())
	switch cursor.NodeType() {
	case xpath.RootNode:
		name = "#document"
	case xpath.TextNode:
		name = "#text"
	case xpath.CommentNode:
		name = "#comment"
	}
	return XMLTemplateNode{name: name, value: cursor.Value()}
}

func qualifiedXMLName(prefix, local string) string {
	if prefix == "" {
		return local
	}
	return prefix + ":" + local
}

func (n XMLTemplateNode) Name() string { return n.name }

func (n XMLTemplateNode) Text() string {
	if n.node == nil {
		return n.value
	}
	return n.node.InnerText()
}

func (n XMLTemplateNode) Attribute(key string) string {
	if n.node != nil {
		for _, a := range n.node.Attr {
			if qualifiedXMLName(a.Name.Space, a.Name.Local) == key {
				return a.Value
			}
		}
	}
	return ""
}

func (n XMLTemplateNode) String() string {
	if n.node == nil {
		return n.value
	}
	return selectedXML(n.node)
}

// The XPath library can panic on dynamic type errors in a valid expression.
func recoverXPathError(err *error) {
	if recover() != nil {
		*err = errors.New("invalid XPath evaluation")
	}
}

func (d *XMLTemplateDocument) Select(body string, expr *xpath.Expr, soap bool, limit int) (value string, err error) {
	root := d.root(body, soap)
	if root == nil {
		return "", nil
	}
	defer recoverXPathError(&err)
	result := expr.Evaluate(xmlquery.CreateXPathNavigator(root))
	nodes, ok := result.(*xpath.NodeIterator)
	if !ok {
		value = fmt.Sprint(result)
	} else if nodes.MoveNext() {
		value = d.current(nodes.Current().(*xmlquery.NodeNavigator)).String()
	}
	if len(value) > limit {
		return "", errors.New("rendered XPath exceeds size limit")
	}
	return value, nil
}

// Nodes collects the matched nodes in XPath order without serializing their subtrees.
func (d *XMLTemplateDocument) Nodes(body string, expr *xpath.Expr, soap bool, limit int) (items []XMLTemplateNode, err error) {
	root := d.root(body, soap)
	if root == nil {
		return nil, nil
	}
	defer recoverXPathError(&err)
	nodes, ok := expr.Evaluate(xmlquery.CreateXPathNavigator(root)).(*xpath.NodeIterator)
	if !ok {
		return nil, nil
	}
	for nodes.MoveNext() {
		if len(items) >= limit {
			return nil, errors.New("too many XPath loop iterations")
		}
		items = append(items, d.current(nodes.Current().(*xmlquery.NodeNavigator)))
	}
	return items, nil
}

// Test applies XPath boolean conversion without serializing the selected nodes.
func (d *XMLTemplateDocument) Test(body string, expr *xpath.Expr, soap bool) (truth bool, err error) {
	root := d.root(body, soap)
	if root == nil {
		return false, nil
	}
	defer recoverXPathError(&err)
	switch result := expr.Evaluate(xmlquery.CreateXPathNavigator(root)).(type) {
	case *xpath.NodeIterator:
		return result.MoveNext(), nil
	case bool:
		return result, nil
	case string:
		return result != "", nil
	case float64:
		return result != 0 && !math.IsNaN(result), nil
	default:
		return false, errors.New("unknown XPath result")
	}
}
