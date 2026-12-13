package rest

import (
	"errors"
	"strconv"
	"unicode/utf16"
)

type stringHelperSpec struct {
	minArgs, maxArgs int
	options          []string
	render           func(*templateRenderer, *templateHelperCall, []loopItem, any, int) (any, error)
}

func stringHelper(name string) (stringHelperSpec, bool) {
	switch name {
	case "yesno":
		return stringHelperSpec{1, 1, []string{"yes", "no", "maybe"}, (*templateRenderer).yesNo}, true
	case "defaultIfEmpty":
		return stringHelperSpec{1, 2, nil, (*templateRenderer).defaultIfEmpty}, true
	case "substring":
		return stringHelperSpec{2, 3, nil, (*templateRenderer).substring}, true
	}
	return stringHelperSpec{}, false
}

func (r *templateRenderer) stringIndex(part templatePart, scope []loopItem) (int, error) {
	text, err := r.textArgument(part, scope)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseInt(text, 10, 32)
	if err != nil {
		return 0, errors.New("expected a 32-bit integer")
	}
	return int(n), nil
}

func (s stringHelperSpec) evaluate(r *templateRenderer, call *templateHelperCall, scope []loopItem, limit int) (any, error) {
	part := call.args[0]
	var value any
	var err error
	if part.collection {
		text, present := r.request.lookup(part)
		if present {
			value = text
		}
	} else {
		value, err = r.operandValue(part, scope)
	}
	if err != nil {
		return nil, err
	}
	if call.name != "defaultIfEmpty" && call.name != "yesno" && !jsonTruthy(value) {
		if len(call.args) > 1 {
			return r.textArgument(call.args[1], scope)
		}
		return nil, nil
	}
	if text, ok := value.(string); ok {
		r.steps += 1 + len(text)/1024
		if r.steps > 65536 {
			return nil, errors.New("string helper work limit exceeded")
		}
	}
	return s.render(r, call, scope, value, limit)
}
func (r *templateRenderer) substring(call *templateHelperCall, scope []loopItem, value any, _ int) (any, error) {
	text, err := jsonTemplateText(value)
	if err != nil {
		return nil, err
	}
	start, err := r.stringIndex(call.args[1], scope)
	if err != nil {
		return nil, err
	}
	units := utf16.Encode([]rune(text))
	end := len(units)
	if len(call.args) == 3 {
		end, err = r.stringIndex(call.args[2], scope)
		if err != nil {
			return nil, err
		}
	}
	if start < 0 || end < start || end > len(units) {
		return nil, errors.New("substring indices outside input")
	}
	return string(utf16.Decode(units[start:end])), nil
}

func (r *templateRenderer) defaultIfEmpty(call *templateHelperCall, scope []loopItem, value any, _ int) (any, error) {
	if jsonTruthy(value) {
		return jsonTemplateText(value)
	}
	if len(call.args) == 1 {
		return "", nil
	}
	if call.args[1].collection {
		return r.textArgument(call.args[1], scope)
	}
	return r.operandValue(call.args[1], scope)
}

func (r *templateRenderer) yesNo(call *templateHelperCall, scope []loopItem, value any, _ int) (any, error) {
	key := "maybe"
	if value != nil {
		flag, ok := value.(bool)
		if !ok {
			return nil, errors.New("yesno expects true, false or null")
		}
		if flag {
			key = "yes"
		} else {
			key = "no"
		}
	}
	if part, ok := call.options[key]; ok {
		if part.collection {
			return r.textArgument(part, scope)
		}
		return r.operandValue(part, scope)
	}
	return key, nil
}
