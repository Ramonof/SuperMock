package models

import (
	"encoding/xml"

	"SuperStub/internal/xmldoc"
	"github.com/antchfx/xmlquery"
)

const xmlNamespace = xmldoc.XMLNamespace
const xmlnsNamespace = xmldoc.XMLNSNamespace

// Keep both the original prefix (for serializing a selected subtree) and
// its in-scope URI (for matching). A nested declaration shadows its parent.
func parseXMLDocument(data []byte) (*xmlquery.Node, error) {
	return readXMLDocument(data, 0)
}

// Formatting retains CDATA and bounds the tree built from a template expression.
func readXMLDocument(data []byte, formatTokenLimit int) (*xmlquery.Node, error) {
	return readXMLWithPrefixes(data, formatTokenLimit, false)
}

func readXMLWithPrefixes(data []byte, formatTokenLimit int, allowUnbound bool) (*xmlquery.Node, error) {
	return xmldoc.Parse(data, formatTokenLimit, allowUnbound)
}

func namespaceDeclaration(name xml.Name) (string, bool) {
	return xmldoc.NamespaceDeclaration(name)
}
