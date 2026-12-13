package models

import (
	"encoding/xml"
	"errors"
	"strings"

	"github.com/antchfx/xmlquery"
)

// FormatTemplateXML preserves qualified names, mixed content and explicit whitespace.
func FormatTemplateXML(input string, pretty bool, limit int) (string, error) {
	doc, err := readXMLDocument([]byte(input), 65536)
	if err != nil {
		return "", err
	}
	out := xmlFormatWriter{limit: limit, pretty: pretty}
	for n := doc.FirstChild; n != nil && out.err == nil; n = n.NextSibling {
		if n != doc.FirstChild && pretty {
			out.text("\n")
		}
		out.node(n, 0, false)
	}
	return out.out.String(), out.err
}

type xmlFormatWriter struct {
	out    strings.Builder
	pretty bool
	limit  int
	err    error
}

func (w *xmlFormatWriter) WriteString(s string) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if len(s) > w.limit-w.out.Len() {
		w.err = errors.New("formatted XML exceeds output limit")
		return 0, w.err
	}
	return w.out.WriteString(s)
}
func (w *xmlFormatWriter) Write(data []byte) (int, error) { return w.WriteString(string(data)) }
func (w *xmlFormatWriter) text(s string)                  { _, _ = w.WriteString(s) }

var xmlTextEscapes = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\r", "&#xD;")

func (w *xmlFormatWriter) indent(depth int) {
	if w.pretty {
		w.text("\n")
		w.text(strings.Repeat("  ", depth))
	}
}

func (w *xmlFormatWriter) node(n *xmlquery.Node, depth int, preserve bool) {
	switch n.Type {
	case xmlquery.TextNode:
		_, _ = xmlTextEscapes.WriteString(w, n.Data)
	case xmlquery.CharDataNode:
		w.text("<![CDATA[")
		w.text(n.Data)
		w.text("]]>")
	case xmlquery.CommentNode:
		w.text("<!--")
		w.text(n.Data)
		w.text("-->")
	case xmlquery.ProcessingInstruction:
		w.text("<?")
		w.text(n.ProcInst.Target)
		if n.ProcInst.Inst != "" {
			w.text(" ")
			w.text(n.ProcInst.Inst)
		}
		w.text("?>")
	case xmlquery.ElementNode:
		w.element(n, depth, preserve)
	}
}

func (w *xmlFormatWriter) element(n *xmlquery.Node, depth int, preserve bool) {
	name := qualifiedXMLName(n.Prefix, n.Data)
	w.text("<")
	w.text(name)
	for _, attr := range n.Attr {
		w.text(" ")
		w.text(qualifiedXMLName(attr.Name.Space, attr.Name.Local))
		w.text("=\"")
		_ = xml.EscapeText(w, []byte(attr.Value))
		w.text("\"")
		if attr.NamespaceURI == xmlNamespace && attr.Name.Local == "space" {
			switch attr.Value {
			case "preserve":
				preserve = true
			case "default":
				preserve = false
			}
		}
	}
	if n.FirstChild == nil {
		w.text("/>")
		return
	}
	w.text(">")
	layout := !preserve && elementOnlyContent(n)
	for child := n.FirstChild; child != nil && w.err == nil; child = child.NextSibling {
		if layout {
			if child.Type == xmlquery.TextNode {
				continue
			}
			w.indent(depth + 1)
		}
		w.node(child, depth+1, preserve)
	}
	if layout {
		w.indent(depth)
	}
	w.text("</")
	w.text(name)
	w.text(">")
}

func elementOnlyContent(n *xmlquery.Node) bool {
	hasMarkup := false
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		switch child.Type {
		case xmlquery.TextNode:
			if strings.Trim(child.Data, " \r\n\t") != "" {
				return false
			}
		case xmlquery.CharDataNode:
			return false
		default:
			hasMarkup = true
		}
	}
	return hasMarkup
}
