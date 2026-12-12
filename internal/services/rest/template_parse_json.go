package rest

import (
	"errors"
	"strings"
)

func (r *templateRenderer) parseJSONValue(call *templateHelperCall, scope []loopItem) (any, error) {
	input, err := r.helperText(call, scope)
	if err != nil {
		return nil, err
	}
	work := len(input)/1024 + 1
	if len(input) > maxTemplateOutput || work > 65536-r.steps {
		return nil, errors.New("template JSON input exceeds processing limit")
	}
	r.steps += work
	input = strings.TrimSpace(input)
	var value any
	if input == "" {
		value = &templateJSONObject{fields: make(map[string]any)}
	} else {
		var doc templateJSONDocument
		if err := doc.parse(input); err != nil {
			return nil, err
		}
		switch doc.value.(type) {
		case []any, *templateJSONObject:
			value = doc.value
		default:
			return nil, errors.New("parseJson requires a JSON object or array")
		}
	}
	if call.assign != "" {
		return nil, r.bindVariable(call.assign, value, false)
	}
	return value, nil
}
