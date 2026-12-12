package models

import (
	"errors"
	"fmt"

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

func (d *XMLTemplateDocument) Select(body string, expr *xpath.Expr, soap bool, limit int) (value string, err error) {
	if !d.parsed {
		d.parsed = true
		d.doc, _ = parseXMLDocument([]byte(body))
	}
	root := d.doc
	if root != nil && soap {
		root = d.soapDocument()
	}
	if root == nil {
		return "", nil
	}
	// The XPath library can panic on dynamic type errors in a valid expression.
	defer func() {
		if recover() != nil {
			value, err = "", errors.New("invalid XPath evaluation")
		}
	}()
	result := expr.Evaluate(xmlquery.CreateXPathNavigator(root))
	nodes, ok := result.(*xpath.NodeIterator)
	if !ok {
		value = fmt.Sprint(result)
	} else if nodes.MoveNext() {
		// WireMock prints the first item when a collection is used directly.
		cursor := nodes.Current().(*xmlquery.NodeNavigator)
		if cursor.NodeType() == xpath.ElementNode {
			n := cursor.Current()
			if original := d.soapOriginals[n]; original != nil {
				n = original
			}
			value = selectedXML(n)
		} else {
			value = cursor.Value()
		}
	}
	if len(value) > limit {
		return "", errors.New("rendered XPath exceeds size limit")
	}
	return value, nil
}
