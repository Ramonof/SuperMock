package rest

import (
	"errors"
	"strconv"
	"strings"

	"golang.org/x/text/encoding"
)

func (p *templateParser) formDeclaration(call *templateHelperCall) error {
	if len(call.args) == 1 {
		return nil
	}
	if len(call.args) != 2 {
		return errors.New("formData requires form text and an optional variable name")
	}
	return p.declareVariable(call, call.args[1])
}

func (r *templateRenderer) formData(call *templateHelperCall, scope []loopItem) (any, error) {
	input, err := r.helperText(call, scope)
	if err != nil {
		return nil, err
	}
	if len(input) > maxTemplateOutput-r.formBytes {
		return nil, errors.New("template form data exceeds size limit")
	}
	r.formBytes += len(input)
	decode, err := r.booleanOption(call, "urlDecode", scope, false)
	if err != nil {
		return nil, err
	}
	nested, err := r.booleanOption(call, "nested", scope, false)
	if err != nil {
		return nil, err
	}
	var codec encoding.Encoding
	if part, ok := call.options["encoding"]; ok && decode {
		charset, err := r.stringArgument(part, scope)
		if err != nil {
			return nil, err
		}
		codec, err = urlCharset(charset)
		if err != nil {
			return nil, err
		}
	}
	form := &templateJSONObject{fields: make(map[string]any)}
	for input != "" {
		if err := r.loopStep(); err != nil {
			return nil, err
		}
		var pair string
		pair, input, _ = strings.Cut(input, "&")
		if nested {
			key, value, ok := strings.Cut(pair, "=")
			if !ok {
				continue
			}
			if decode {
				key, err = transformURL(key, codec, true, maxTemplateOutput)
				if err != nil {
					return nil, err
				}
				value, err = transformURL(value, codec, true, maxTemplateOutput)
				if err != nil {
					return nil, err
				}
			}
			if err = insertFormField(form, key, value); err != nil {
				return nil, err
			}
			continue
		}
		// WireMock's form parser skips pairs without a value and decodes values only.
		key, rest, ok := strings.Cut(strings.TrimRight(pair, "="), "=")
		if !ok {
			continue
		}
		value, _, _ := strings.Cut(rest, "=")
		value = strings.TrimFunc(value, func(c rune) bool { return c <= 0x20 })
		if decode {
			value, err = transformURL(value, codec, true, maxTemplateOutput)
			if err != nil {
				return nil, err
			}
		}
		switch prev := form.fields[key].(type) {
		case nil:
			form.SetValueForKey(key, value)
		case string:
			form.fields[key] = []any{prev, value}
		case []any:
			form.fields[key] = append(prev, value)
		}
	}
	if call.assign != "" {
		return nil, r.bindVariable(call.assign, form, true)
	}
	return form, nil
}

func formValue(form *templateJSONObject, p templatePart) any {
	if form == nil {
		return nil
	}
	if len(p.properties) == 0 {
		return form
	}
	var value any = form
	for i, property := range p.properties {
		if object, ok := value.(*templateJSONObject); ok {
			value = object.fields[property]
			continue
		}
		if i != len(p.properties)-1 || value == nil {
			return nil
		}
		return formElement(value, property)
	}
	return value
}

func formElement(value any, key string) any {
	values, ok := value.([]any)
	if !ok {
		values = []any{value}
	}
	switch key {
	case "first":
		return values[0]
	case "last":
		return values[len(values)-1]
	}
	i, err := strconv.Atoi(key)
	if err != nil {
		return nil
	}
	item, _ := indexedValue(values, i)
	return item
}

// Nested form keys use object members, never integer allocations from
// untrusted indexes. Only a trailing [] explicitly denotes an array.
func insertFormField(form *templateJSONObject, key, value string) error {
	const maxDepth = 16
	invalid := errors.New("invalid nested form key")
	conflict := errors.New("conflicting nested form fields")
	field, rest, more := strings.Cut(key, "[")
	if field == "" || strings.Contains(field, "]") {
		return invalid
	}
	array := false
	for depth := 0; more; depth++ {
		if depth >= maxDepth {
			return invalid
		}
		member, tail, ok := strings.Cut(rest, "]")
		if !ok || strings.Contains(member, "[") {
			return invalid
		}
		if member == "" {
			if tail != "" {
				return invalid
			}
			array = true
			break
		}
		next, exists := form.fields[field]
		if !exists {
			next = &templateJSONObject{fields: map[string]any{}}
			form.SetValueForKey(field, next)
		}
		form, ok = next.(*templateJSONObject)
		if !ok {
			return conflict
		}
		field = member
		rest, more = strings.CutPrefix(tail, "[")
		if !more && tail != "" {
			return invalid
		}
	}
	switch prev := form.fields[field].(type) {
	case nil:
		if array {
			form.SetValueForKey(field, []any{value})
		} else {
			form.SetValueForKey(field, value)
		}
	case string:
		form.fields[field] = []any{prev, value}
	case []any:
		form.fields[field] = append(prev, value)
	default:
		return conflict
	}
	return nil
}
