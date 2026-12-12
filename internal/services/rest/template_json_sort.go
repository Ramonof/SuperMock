package rest

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/ohler55/ojg/jp"
)

func (r *templateRenderer) sortJSON(call *templateHelperCall, scope []loopItem) (any, error) {
	doc, err := r.pathDocument(templatePart{pathSource: &call.args[0]}, scope)
	if err != nil {
		return nil, err
	}
	path, err := r.stringArgument(call.args[1], scope)
	if err != nil {
		return nil, err
	}
	if len(path) == 0 || len(path) > 4096 || path[0] != '$' {
		return nil, errors.New("jsonSort requires a rooted array path")
	}
	expr, err := jp.ParseString(path)
	if err != nil {
		return nil, err
	}
	wildcard := -1
	for i, frag := range expr[1:] {
		switch frag.(type) {
		case jp.Child, jp.Nth:
		case jp.Wildcard:
			if wildcard != -1 {
				return nil, errors.New("jsonSort requires exactly one array wildcard")
			}
			wildcard = i + 1
		default:
			return nil, errors.New("unsupported jsonSort path segment")
		}
	}
	if wildcard == -1 || len(expr) > 128 {
		return nil, errors.New("jsonSort requires one array wildcard within the path limit")
	}
	option := func(key, first, second string) (string, error) {
		p, ok := call.options[key]
		if !ok {
			return first, nil
		}
		s, err := r.stringArgument(p, scope)
		if err == nil && s != first && s != second {
			err = fmt.Errorf("jsonSort %s must be %s or %s", key, first, second)
		}
		return s, err
	}
	order, err := option("order", "asc", "desc")
	if err != nil {
		return nil, err
	}
	nulls, err := option("nulls", "first", "last")
	if err != nil {
		return nil, err
	}
	return editJSONPath(doc.value, expr[1:wildcard], func(value any) (any, error) {
		items, ok := value.([]any)
		if !ok {
			return nil, errors.New("jsonSort wildcard must address an array")
		}
		return r.sortedJSONItems(items, expr[wildcard+1:], order == "desc", nulls == "last")
	})
}

// Copy only the containers on the way to the edited value. Other template
// expressions may still refer to the original document and its members.
func editJSONPath(value any, path jp.Expr, edit func(any) (any, error)) (any, error) {
	if len(path) == 0 {
		return edit(value)
	}
	switch key := path[0].(type) {
	case jp.Child:
		if obj, ok := value.(*templateJSONObject); ok {
			if old, found := obj.ValueForKey(string(key)); found {
				child, err := editJSONPath(old, path[1:], edit)
				if err != nil {
					return nil, err
				}
				fields := maps.Clone(obj.fields)
				fields[string(key)] = child
				return &templateJSONObject{keys: obj.keys, fields: fields}, nil
			}
		}
	case jp.Nth:
		if list, ok := value.([]any); ok {
			index := int(key)
			if index < 0 {
				index += len(list)
			}
			if index >= 0 && index < len(list) {
				child, err := editJSONPath(list[index], path[1:], edit)
				if err != nil {
					return nil, err
				}
				result := slices.Clone(list)
				result[index] = child
				return result, nil
			}
		}
	}
	return nil, errors.New("JSON edit path does not match the document")
}

func (r *templateRenderer) sortedJSONItems(items []any, path jp.Expr, descending, nullsLast bool) ([]any, error) {
	work := 1 + len(path)
	if len(items) > (65536-r.steps)/work {
		return nil, errors.New("jsonSort exceeds template processing limit")
	}
	r.steps += len(items) * work
	type entry struct{ key, value any }
	entries := make([]entry, len(items))
	var first any
	for i, value := range items {
		key := value
		if len(path) > 0 {
			key, _ = path.FirstFound(value)
		}
		if key != nil {
			if first == nil {
				first = key
			}
			if _, ok, err := templateOrder(first, key); err != nil {
				return nil, err
			} else if !ok {
				return nil, errors.New("jsonSort keys must be uniformly numbers, strings or booleans")
			}
		}
		entries[i] = entry{key: key, value: value}
	}
	var sortErr error
	slices.SortStableFunc(entries, func(a, b entry) int {
		if sortErr != nil {
			return 0
		}
		if sortErr = r.loopStep(); sortErr != nil {
			return 0
		}
		if a.key == nil || b.key == nil {
			if a.key == nil && b.key == nil {
				return 0
			}
			if (a.key == nil) == nullsLast {
				return 1
			}
			return -1
		}
		var cmp int
		cmp, _, sortErr = templateOrder(a.key, b.key)
		if descending {
			return -cmp
		}
		return cmp
	})
	if sortErr != nil {
		return nil, sortErr
	}
	result := make([]any, len(entries))
	for i, entry := range entries {
		result[i] = entry.value
	}
	return result, nil
}
