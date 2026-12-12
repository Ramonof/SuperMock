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
	if err := r.checkJSONInput(input); err != nil {
		return nil, err
	}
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

func (r *templateRenderer) checkJSONInput(input string) error {
	work := len(input)/1024 + 1
	if len(input) > maxTemplateOutput || work > 65536-r.steps {
		return errors.New("template JSON input exceeds processing limit")
	}
	r.steps += work
	return nil
}
