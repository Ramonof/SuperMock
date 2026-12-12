package rest

import (
	"encoding/json"
	"errors"
	"strconv"
)

func (r *templateRenderer) templateRange(args []templatePart, scope []loopItem) ([]any, error) {
	var bounds [2]int64
	for i, arg := range args {
		v, err := r.operandValue(arg, scope)
		if err != nil {
			return nil, err
		}
		var s string
		switch v := v.(type) {
		case json.Number:
			s = v.String()
		case string:
			s = v
		}
		bounds[i], err = strconv.ParseInt(s, 10, 32)
		if err != nil {
			return nil, errors.New("range bounds must be 32-bit integers")
		}
	}
	// Compute in 64 bits to check the full int32 range before allocating.
	count := bounds[1] - bounds[0] + 1
	if count < 0 {
		return nil, errors.New("negative range length")
	}
	if count > int64(65536-r.steps) {
		return nil, errors.New("too many template range elements")
	}
	r.steps += int(count)
	values := make([]any, int(count))
	for i := range values {
		values[i] = json.Number(strconv.FormatInt(bounds[0]+int64(i), 10))
	}
	return values, nil
}
