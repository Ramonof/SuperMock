package rest

import (
	"encoding/json"
	"errors"
	"strconv"
)

func (r *templateRenderer) templateSize(arg templatePart, scope []loopItem) (any, error) {
	value, err := r.operandValue(arg, scope)
	if err != nil {
		return nil, err
	}
	var size int
	switch v := value.(type) {
	case string:
		// Charge for scanning text so a loop cannot repeatedly scan a large body for free.
		work := len(v)/1024 + 1
		if work > 65536-r.steps {
			return nil, errors.New("template string size work limit exceeded")
		}
		r.steps += work
		for _, ch := range v {
			size++
			if ch > 0xffff {
				size++
			} // Java strings count supplementary characters as two UTF-16 units.
		}
	case []any:
		size = len(v)
	case *templateJSONObject:
		size = len(v.fields)
	default:
		return nil, nil
	}
	return json.Number(strconv.Itoa(size)), nil
}
