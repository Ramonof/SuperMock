package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	"github.com/antchfx/xmlquery"
	"github.com/antchfx/xpath"
)

type xmlPathPattern struct {
	source     json.RawMessage
	namespaces map[string]string
	expr       *xpath.Expr
	text       *StringMatcher
	xml        *xmlBodyPattern
}

func newXMLPathPattern(fields map[string]json.RawMessage) (*xmlPathPattern, error) {
	raw := fields["matchesXPath"]
	p := &xmlPathPattern{source: bytes.Clone(raw)}
	if ns, ok := fields["xPathNamespaces"]; ok {
		if json.Unmarshal(ns, &p.namespaces) != nil || p.namespaces == nil {
			return nil, errors.New("xPathNamespaces requires an object of prefix and URI pairs")
		}
	}
	if len(fields) > 1 && (len(fields) != 2 || fields["xPathNamespaces"] == nil) {
		return nil, errors.New("unexpected XPath condition option")
	}
	bindings := map[string]string{"xml": xmlNamespace}
	for prefix, uri := range p.namespaces {
		if strings.TrimSpace(prefix) == "" || strings.TrimSpace(uri) == "" || strings.ContainsAny(prefix, ": \t\r\n") || prefix == "xmlns" || (prefix == "xml") != (uri == xmlNamespace) {
			return nil, errors.New("invalid XPath namespace binding")
		}
		bindings[prefix] = uri
	}
	expression := raw
	if raw[0] == '{' {
		var sub map[string]json.RawMessage
		if err := json.Unmarshal(raw, &sub); err != nil {
			return nil, err
		}
		expression = sub["expression"]
		delete(sub, "expression")
		if len(sub) > 0 {
			if _, ok := sub["equalToXml"]; ok {
				var err error
				p.xml, err = newXMLBodyPattern(sub)
				if err != nil {
					return nil, err
				}
			} else {
				b, err := json.Marshal(sub)
				if err != nil {
					return nil, err
				}
				remaining := 256
				p.text = &StringMatcher{}
				if err = p.text.decode(b, 0, &remaining, xmlPathValue); err != nil {
					return nil, err
				}
			}
		}
	}
	var source string
	if json.Unmarshal(expression, &source) != nil || strings.TrimSpace(source) == "" {
		return nil, errors.New("matchesXPath requires an XPath expression")
	}
	expr, err := xpath.CompileWithNS(source, bindings)
	if err != nil {
		return nil, err
	}
	p.expr = expr
	return p, nil
}

func (p *xmlPathPattern) matches(doc *xmlquery.Node) (matched bool) {
	// Type errors in XPath predicates can be reported as evaluator panics.
	defer func() {
		if recover() != nil {
			matched = false
		}
	}()
	it := p.expr.Select(xmlquery.CreateXPathNavigator(doc))
	for it.MoveNext() {
		if p.xml == nil && p.text == nil {
			return true
		}
		cursor := it.Current().(*xmlquery.NodeNavigator)
		node := cursor.Current()
		if p.xml != nil {
			if cursor.NodeType() == xpath.ElementNode && p.xml.matches(xmlValue{kind: xmlquery.DocumentNode, children: []xmlValue{p.xml.normalization().normalize(node)}}) {
				return true
			}
			continue
		}
		if p.text.accepts([]string{xpathText(cursor)}) {
			return true
		}
	}
	return false
}

func xpathText(cursor *xmlquery.NodeNavigator) string {
	if cursor.NodeType() == xpath.ElementNode {
		return selectedXML(cursor.Current())
	}
	return cursor.Value()
}

// Recording needs one unambiguous value. Do not silently take the first
// match when a selector returns several nodes.
func (p *xmlPathPattern) recordingValue(doc *xmlquery.Node) (value string, ok bool) {
	if doc == nil {
		return "", false
	}
	defer func() {
		if recover() != nil {
			value, ok = "", false
		}
	}()
	it := p.expr.Select(xmlquery.CreateXPathNavigator(doc))
	if !it.MoveNext() {
		return "", false
	}
	value = xpathText(it.Current().(*xmlquery.NodeNavigator))
	if it.MoveNext() {
		return "", false
	}
	return value, true
}

// XPath selects a subtree. Preserve namespace declarations that were in
// scope at its root when formatting that subtree for a text matcher.
func selectedXML(n *xmlquery.Node) string {
	copyNode := *n
	copyNode.Attr = append([]xmlquery.Attr(nil), n.Attr...)
	seen := map[string]bool{}
	for ancestor := n; ancestor != nil; ancestor = ancestor.Parent {
		for _, attr := range ancestor.Attr {
			prefix, ok := namespaceDeclaration(attr.Name)
			if !ok || seen[prefix] {
				continue
			}
			seen[prefix] = true
			if ancestor != n {
				copyNode.Attr = append(copyNode.Attr, attr)
			}
		}
	}
	return copyNode.OutputXMLWithOptions(xmlquery.WithOutputSelf(), xmlquery.WithPreserveSpace(), xmlquery.WithEmptyTagSupport())
}
