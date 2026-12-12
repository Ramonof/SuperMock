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
	input, err := r.encodingInput(call, scope)
	if err != nil {
		return nil, err
	}
	if len(input) > maxTemplateOutput-r.formBytes {
		return nil, errors.New("template form data exceeds size limit")
	}
	r.formBytes += len(input)
	decode, err := r.encodingOption(call, "urlDecode", scope, false)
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
	value := form.fields[p.properties[0]]
	if len(p.properties) == 1 {
		return value
	}
	if len(p.properties) != 2 || value == nil {
		return nil
	}
	values, ok := value.([]any)
	if !ok {
		values = []any{value}
	}
	key := p.properties[1]
	switch key {
	case "first":
		return values[0]
	case "last":
		return values[len(values)-1]
	}
	i, err := strconv.Atoi(key)
	if i < 0 {
		i += len(values)
	}
	if err != nil || i < 0 || i >= len(values) {
		return nil
	}
	return values[i]
}
