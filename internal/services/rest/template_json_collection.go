package rest

import (
	"encoding/json"
	"errors"
	"net/textproto"
	"slices"
	"strconv"
	"strings"

	"github.com/ohler55/ojg/jp"
)

// Bracketed segments address literal keys containing dots or spaces.
func parseJSONProperties(s string) ([]string, error) {
	var path []string
	for s != "" {
		var key, tail string
		if strings.HasPrefix(s, "[") {
			var ok bool
			key, tail, ok = strings.Cut(s[1:], "]")
			if !ok {
				return nil, errors.New("unclosed JSON property")
			}
		} else {
			i := strings.IndexByte(s, '.')
			if i < 0 {
				i = len(s)
			}
			key, tail = s[:i], s[i:]
			if key == "" || strings.ContainsAny(key, " []\t\r\n()|{}") {
				return nil, errors.New("invalid JSON property")
			}
		}
		path = append(path, key)
		if tail == "" {
			break
		}
		if tail[0] != '.' || len(tail) == 1 {
			return nil, errors.New("invalid JSON property path")
		}
		s = tail[1:]
	}
	return path, nil
}

func scopedJSONValue(p templatePart, scope []loopItem) any {
	item := scope[len(scope)-1-p.depth]
	if item.requestList && len(p.properties) == 1 {
		index := 0
		switch p.properties[0] {
		case "first":
		case "last":
			index = -1
		default:
			var err error
			index, err = strconv.Atoi(p.properties[0])
			if err != nil {
				return nil
			}
		}
		v, _ := indexedValue(item.jsonValue.([]any), index)
		return v
	}
	return jsonPropertyValue(item.jsonValue, p.properties)
}

func isRequestMap(value any) bool {
	obj, ok := value.(*templateJSONObject)
	return ok && obj != nil && obj.requestValues
}

func jsonPropertyValue(value any, path []string) any {
	if len(path) == 2 && isRequestMap(value) {
		v, ok := value.(*templateJSONObject).ValueForKey(path[0])
		if !ok {
			return nil
		}
		return formElement(v, path[1])
	}
	for _, key := range path {
		switch v := value.(type) {
		case *templateJSONObject:
			value, _ = v.ValueForKey(key)
		case []any:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(v) {
				return nil
			}
			value = v[i]
		default:
			return nil
		}
	}
	return value
}

// JSONPath uses jp.Keyed to traverse these objects. Keep the member order from
// the wire so {{@first}}, {{@last}} and key aliases agree across requests.
type templateJSONObject struct {
	mimeHeaders   bool
	requestValues bool
	keys          []string
	fields        map[string]any
}

func (o *templateJSONObject) Keys() []string { return slices.Clone(o.keys) }
func (o *templateJSONObject) ValueForKey(key string) (any, bool) {
	if o.mimeHeaders {
		key = textproto.CanonicalMIMEHeaderKey(key)
	}
	v, ok := o.fields[key]
	return v, ok
}
func (o *templateJSONObject) SetValueForKey(key string, v any) {
	if _, ok := o.fields[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.fields[key] = v
}
func (o *templateJSONObject) RemoveValueForKey(key string) {
	if i := slices.Index(o.keys, key); i >= 0 {
		o.keys = slices.Delete(o.keys, i, i+1)
		delete(o.fields, key)
	}
}

func readTemplateJSON(d *json.Decoder) (any, error) {
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch t {
	case json.Delim('{'):
		o := &templateJSONObject{fields: make(map[string]any)}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return nil, err
			}
			v, err := readTemplateJSON(d)
			if err != nil {
				return nil, err
			}
			o.SetValueForKey(key.(string), v)
		}
		_, err = d.Token()
		return o, err
	case json.Delim('['):
		a := []any{}
		for d.More() {
			v, err := readTemplateJSON(d)
			if err != nil {
				return nil, err
			}
			a = append(a, v)
		}
		_, err = d.Token()
		return a, err
	default:
		return t, nil
	}
}

// Preserve the existing jsonPath serialization of objects and exact numbers.
func plainTemplateJSON(value any) any {
	switch v := value.(type) {
	case *templateJSONObject:
		m := make(map[string]any, len(v.fields))
		for key, child := range v.fields {
			m[key] = plainTemplateJSON(child)
		}
		return m
	case []any:
		a := make([]any, len(v))
		for i, child := range v {
			a[i] = plainTemplateJSON(child)
		}
		return a
	default:
		return value
	}
}

func jsonTemplateText(value any) (string, error) {
	switch v := value.(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	default:
		data, err := json.Marshal(plainTemplateJSON(value))
		return string(data), err
	}
}

func jsonLoopItems(value any, limit int) ([]loopItem, error) {
	switch v := value.(type) {
	case []any:
		if len(v) > limit {
			return nil, errors.New("too many template loop iterations")
		}
		items := make([]loopItem, len(v))
		for i, child := range v {
			items[i] = loopItem{jsonValue: child}
		}
		return items, nil
	case *templateJSONObject:
		if len(v.keys) > limit {
			return nil, errors.New("too many template loop iterations")
		}
		items := make([]loopItem, len(v.keys))
		for i, k := range v.keys {
			child := v.fields[k]
			if s, ok := child.(string); ok && v.requestValues {
				child = []any{s}
			}
			items[i] = loopItem{jsonValue: child, key: &v.keys[i], requestList: v.requestValues}
		}
		return items, nil
	default:
		return nil, nil
	}
}

func (doc *templateJSONDocument) items(path jp.Expr, limit int) ([]loopItem, error) {
	if doc.value == nil {
		return nil, nil
	}
	if path.Normal() {
		v, _ := path.FirstFound(doc.value)
		return jsonLoopItems(v, limit)
	}
	hits, err := doc.locations(path, limit+1)
	if err != nil {
		return nil, err
	}
	if len(hits) > limit {
		return nil, errors.New("too many template loop iterations")
	}
	items := make([]loopItem, len(hits))
	for i, hit := range hits {
		v, _ := hit.FirstFound(doc.value)
		items[i] = loopItem{jsonValue: v}
	}
	return items, nil
}
