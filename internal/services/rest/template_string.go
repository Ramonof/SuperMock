package rest

import (
	"errors"
	"strconv"
	"unicode/utf16"
)

type stringHelperSpec struct {
	minArgs, maxArgs int
	options          []string
	render           func(*templateRenderer, *templateHelperCall, []loopItem, int) (any, error)
}

func stringHelper(name string) (stringHelperSpec, bool) {
	switch name {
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

func (r *templateRenderer) substring(call *templateHelperCall, scope []loopItem, _ int) (any, error) {
	text, err := r.textArgument(call.args[0], scope)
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
