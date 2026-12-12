package rest

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

type joinOutput struct {
	strings.Builder
	limit int
	err   error
}

func (out *joinOutput) appendText(s string) {
	if out.err != nil {
		return
	}
	if len(s) > out.limit-out.Len() {
		out.err = errors.New("joined value exceeds size limit")
		return
	}
	out.WriteString(s)
}

// Preserve the input's key order for objects inside a joined collection.
func (out *joinOutput) appendValue(v any) {
	switch value := v.(type) {
	case nil:
	case string:
		out.appendText(value)
	case json.Number:
		out.appendText(value.String())
	case bool:
		out.appendText(strconv.FormatBool(value))
	case []any:
		out.appendText("[")
		for i, item := range value {
			if out.err != nil {
				return
			}
			if i > 0 {
				out.appendText(", ")
			}
			out.appendValue(item)
		}
		out.appendText("]")
	case *templateJSONObject:
		out.appendText("{")
		for i, key := range value.keys {
			if out.err != nil {
				return
			}
			if i > 0 {
				out.appendText(", ")
			}
			out.appendText(key)
			out.appendText("=")
			out.appendValue(value.fields[key])
		}
		out.appendText("}")
	default:
		out.err = errors.New("unsupported join value")
	}
}

func (r *templateRenderer) stringArgument(p templatePart, scope []loopItem) (string, error) {
	v, err := r.operandValue(p, scope)
	if err != nil {
		return "", err
	}
	s, ok := v.(string)
	if !ok {
		return "", errors.New("expected a string argument")
	}
	return s, nil
}

func (r *templateRenderer) join(call *templateHelperCall, scope []loopItem, limit int) (string, error) {
	values, delimiter := call.joinArguments()
	first, err := r.operandValue(values[0], scope)
	if err != nil {
		return "", err
	}
	items, isList := first.([]any)
	if call.name == "join" && (first == nil || isList && len(items) == 0) {
		return "", nil
	}
	sep, err := r.stringArgument(delimiter, scope)
	if err != nil {
		return "", err
	}
	out := joinOutput{limit: limit}
	affix := func(key string) error {
		s, err := r.joinAffix(call, key, scope)
		if err != nil {
			return err
		}
		out.appendText(s)
		return out.err
	}
	if err := affix("prefix"); err != nil {
		return "", err
	}
	count := len(values)
	if isList {
		count = len(items)
	}
	for i := 0; i < count; i++ {
		if err := r.loopStep(); err != nil {
			return "", err
		}
		if i > 0 {
			out.appendText(sep)
		}
		item := first
		if isList {
			item = items[i]
		} else if i > 0 {
			item, err = r.operandValue(values[i], scope)
			if err != nil {
				return "", err
			}
		}
		out.appendValue(item)
		if out.err != nil {
			return "", out.err
		}
	}
	if err := affix("suffix"); err != nil {
		return "", err
	}
	return out.String(), nil
}

func (r *templateRenderer) joinAffix(call *templateHelperCall, key string, scope []loopItem) (string, error) {
	part, ok := call.options[key]
	if !ok {
		return "", nil
	}
	return r.stringArgument(part, scope)
}

func (call *templateHelperCall) joinArguments() ([]templatePart, templatePart) {
	if call.name == "arrayJoin" {
		return call.args[1:], call.args[0]
	}
	last := len(call.args) - 1
	return call.args[:last], call.args[last]
}
