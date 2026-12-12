package rest

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

func (r *templateRenderer) templateArray(args []templatePart, scope []loopItem) ([]any, error) {
	items := make([]any, 0, len(args))
	remaining := maxTemplateOutput - len(args) - 1
	for _, arg := range args {
		if err := r.loopStep(); err != nil {
			return nil, err
		}
		v, err := r.operandValue(arg, scope)
		if err != nil {
			return nil, err
		}
		if !sampleFits(v, &remaining) {
			return nil, errors.New("generated array exceeds size limit")
		}
		items = append(items, v)
	}
	return items, nil
}

func arrayPosition(value any, last int) (int, error) {
	var text string
	switch v := value.(type) {
	case string:
		text = v
	case json.Number:
		text = v.String()
	}
	var index int
	switch {
	case strings.EqualFold(text, "end"):
		index = last
	case strings.EqualFold(text, "start"):
		index = 0
	default:
		n, err := strconv.ParseInt(text, 10, 32)
		if err != nil {
			return 0, errors.New("position requires start, end or an integer")
		}
		index = int(n)
	}
	if index < 0 || index > last {
		return 0, errors.New("position outside array bounds")
	}
	return index, nil
}

func (r *templateRenderer) arrayEditPosition(call *templateHelperCall, scope []loopItem, last int) (int, error) {
	value := any("end")
	if part, ok := call.options["position"]; ok {
		var err error
		value, err = r.operandValue(part, scope)
		if err != nil {
			return 0, err
		}
	}
	return arrayPosition(value, last)
}

func (r *templateRenderer) editArray(call *templateHelperCall, scope []loopItem) ([]any, error) {
	source, err := r.operandValue(call.args[0], scope)
	if err != nil {
		return nil, err
	}
	if source == nil && call.name == "arrayAdd" {
		return []any{}, nil
	}
	items, ok := source.([]any)
	if !ok {
		return nil, errors.New(call.name + " requires an array")
	}
	last := len(items)
	resultLen := len(items) + 1
	removing := call.name == "arrayRemove"
	if removing {
		last--
		resultLen = len(items) - 1
	}
	i, err := r.arrayEditPosition(call, scope, last)
	if err != nil {
		return nil, err
	}
	if resultLen > 65536-r.steps {
		return nil, errors.New("too many template array elements")
	}
	r.steps += resultLen
	result := make([]any, resultLen)
	copy(result, items[:i])
	if removing {
		copy(result[i:], items[i+1:])
	} else {
		value, err := r.operandValue(call.args[1], scope)
		if err != nil {
			return nil, err
		}
		result[i] = value
		copy(result[i+1:], items[i:])
	}
	remaining := maxTemplateOutput
	if !sampleFits(result, &remaining) {
		return nil, errors.New("generated array exceeds size limit")
	}
	return result, nil
}
