package graphql

import (
	"net/http"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/formatter"
	"github.com/vektah/gqlparser/v2/parser"
)

// RecordingQuery keeps one executable operation so replaying a different
// operation from the same document cannot return this operation's response.
func RecordingQuery(r *http.Request, body []byte) string {
	source, name, _, err := readOperation(r, body)
	if err != nil || len(source) == 0 || len(source) > 64<<10 {
		return ""
	}
	doc, err := parser.ParseQueryWithTokenLimit(&ast.Source{Input: source}, 8192)
	if err != nil {
		return ""
	}
	op := doc.Operations.ForName(name)
	if op == nil {
		return ""
	}
	for _, other := range doc.Operations {
		if other != op && other.Name == op.Name {
			return ""
		}
	}
	used, err := boundSelections(doc, op)
	if err != nil {
		return ""
	}
	fragments := make(ast.FragmentDefinitionList, 0, len(used))
	for _, fragment := range doc.Fragments {
		if pending, referenced := used[fragment.Name]; referenced {
			if !pending { // Two definitions for a referenced fragment.
				return ""
			}
			used[fragment.Name] = false
			fragments = append(fragments, fragment)
		}
	}
	if len(fragments) != len(used) { // A referenced fragment has no definition.
		return ""
	}
	if len(doc.Operations) == 1 && len(fragments) == len(doc.Fragments) {
		return source
	}
	doc.Operations = ast.OperationList{op}
	doc.Fragments = fragments
	var out strings.Builder
	formatter.NewFormatter(&out, formatter.WithCompacted()).FormatQueryDocument(doc)
	if out.Len() > 64<<10 {
		return ""
	}
	return out.String()
}
