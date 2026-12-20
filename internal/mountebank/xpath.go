package mountebank

import (
	"encoding/json"
	"errors"
	"strings"

	"SuperStub/internal/xmldoc"
	"github.com/antchfx/xmlquery"
	"github.com/antchfx/xpath"
)

func xpathSelector(raw json.RawMessage, sensitive bool) (selector, error) {
	var config map[string]json.RawMessage
	var source string
	if json.Unmarshal(raw, &config) != nil || json.Unmarshal(config["selector"], &source) != nil || strings.TrimSpace(source) == "" {
		return nil, errors.New("xpath requires a nonempty selector")
	}
	delete(config, "selector")
	var ns map[string]string
	if namespaces, ok := config["ns"]; ok {
		if json.Unmarshal(namespaces, &ns) != nil || ns == nil {
			return nil, errors.New("xpath ns requires a mapping of prefixes to URIs")
		}
		delete(config, "ns")
	}
	if len(config) != 0 {
		return nil, errors.New("unexpected xpath option")
	}
	fold := func(s string) string {
		if sensitive {
			return s
		}
		return strings.ToLower(s)
	}
	bindings := map[string]string{}
	for prefix, uri := range ns {
		prefix, uri = fold(prefix), fold(uri)
		if prefix == "" || strings.ContainsAny(prefix, ": \t\r\n") || strings.TrimSpace(uri) == "" || prefix == "xmlns" || uri == fold(xmldoc.XMLNSNamespace) || (prefix == "xml") != (uri == fold(xmldoc.XMLNamespace)) || bindings[prefix] != "" {
			return nil, errors.New("invalid xpath namespace binding")
		}
		bindings[prefix] = uri
	}
	bindings["xml"] = fold(xmldoc.XMLNamespace)
	expr, err := xpath.CompileWithNS(fold(source), bindings)
	if err != nil {
		return nil, err
	}
	return func(_ *input, _, raw string) (values []any, valid bool) {
		doc, err := xmldoc.Parse([]byte(raw), 0, false)
		if err != nil {
			return nil, false
		}
		if !sensitive {
			foldXML(doc)
		}
		// Some XPath type mismatches surface only during evaluation.
		defer func() {
			if recover() != nil {
				values, valid = nil, false
			}
		}()
		switch result := expr.Evaluate(xmlquery.CreateXPathNavigator(doc)).(type) {
		case *xpath.NodeIterator:
			for result.MoveNext() {
				values = append(values, result.Current().Value())
			}
			return values, true
		case string, bool, float64:
			return []any{result}, true
		default:
			return nil, false
		}
	}, nil
}

// Fold a private tree after validation, so mismatched tags stay invalid
// and CDATA and character references are decoded before comparison.
func foldXML(n *xmlquery.Node) {
	n.Data = strings.ToLower(n.Data)
	n.Prefix = strings.ToLower(n.Prefix)
	n.NamespaceURI = strings.ToLower(n.NamespaceURI)
	for i := range n.Attr {
		attr := &n.Attr[i]
		attr.Name.Space = strings.ToLower(attr.Name.Space)
		attr.Name.Local = strings.ToLower(attr.Name.Local)
		attr.NamespaceURI = strings.ToLower(attr.NamespaceURI)
		attr.Value = strings.ToLower(attr.Value)
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		foldXML(child)
	}
}
