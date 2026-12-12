package rest

import (
	"errors"
	"strings"

	"github.com/ohler55/ojg/jp"
)

func (r *templateRenderer) removeJSON(call *templateHelperCall, scope []loopItem, limit int) (string, error) {
	source := call.args[0]
	value, err := r.operandValue(source, scope)
	if err != nil {
		return "", err
	}
	if source.collection {
		value, _ = r.request.lookup(source)
	}
	original, hasText := value.(string)
	if hasText {
		value, err = r.parseJSONEditText(original)
		if err != nil {
			return "", err
		}
	}
	if value == nil {
		if !hasText && source.field != "constant" {
			return "", errors.New("missing jsonRemove input")
		}
		return "null", nil
	}
	s, err := r.stringArgument(call.args[1], scope)
	if err != nil {
		return "", err
	}
	if len(s) == 0 || len(s) > 4096 || s[0] != '$' {
		return "", errors.New("jsonRemove requires a rooted path")
	}
	// WireMock accepts a dot between the root and a bracketed filter.
	if strings.HasPrefix(s, "$.[") {
		s = "$" + s[2:]
	}
	expr, err := jp.ParseString(s)
	if err != nil || len(expr) < 2 || len(expr) > 128 {
		return "", errors.New("invalid jsonRemove path")
	}
	doc := templateJSONDocument{value: value}
	var hits []jp.Expr
	if expr.Normal() {
		hits = expr.Locate(value, 1)
	} else {
		hits, err = doc.locations(expr, 4097)
		if err != nil {
			return "", err
		}
	}
	if len(hits) > 4096 {
		return "", errors.New("too many jsonRemove matches")
	}
	if len(hits) == 0 && hasText {
		if len(original) > limit {
			return "", errors.New("jsonRemove output exceeds size limit")
		}
		return original, nil
	}
	root := new(jsonRemoval)
	for _, hit := range hits {
		if len(hit) > 65536-r.steps {
			return "", errors.New("jsonRemove exceeds processing limit")
		}
		r.steps += len(hit)
		node := root
		for _, key := range hit[1:] {
			if node.children == nil {
				node.children = make(map[jp.Frag]*jsonRemoval)
			}
			child := node.children[key]
			if child == nil {
				child = new(jsonRemoval)
				node.children[key] = child
			}
			node = child
		}
		node.remove = true
	}
	return writeTemplateJSON(root.apply(value), false, limit)
}

// Paths use original indexes. Rebuild each affected container once so
// removing adjacent indexes and overlapping matches is order-independent.
type jsonRemoval struct {
	remove   bool
	children map[jp.Frag]*jsonRemoval
}

func (n *jsonRemoval) apply(value any) any {
	if n == nil || len(n.children) == 0 {
		return value
	}
	switch v := value.(type) {
	case []any:
		out := make([]any, 0, len(v))
		for i, item := range v {
			child := n.children[jp.Nth(i)]
			if child == nil || !child.remove {
				out = append(out, child.apply(item))
			}
		}
		return out
	case *templateJSONObject:
		out := &templateJSONObject{fields: make(map[string]any, len(v.fields))}
		for _, k := range v.keys {
			child := n.children[jp.Child(k)]
			if child == nil || !child.remove {
				out.SetValueForKey(k, child.apply(v.fields[k]))
			}
		}
		return out
	default:
		return value
	}
}
